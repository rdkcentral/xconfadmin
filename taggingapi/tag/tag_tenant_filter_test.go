package tag

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rdkcentral/xconfwebconfig/db"

	"github.com/stretchr/testify/assert"
)

// tagChecks records the tag ids the tenant filter asks Cassandra about.
type tagChecks struct {
	mu    sync.Mutex
	asked []string
}

func (c *tagChecks) sorted() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Sorted(slices.Values(c.asked))
}

// withStoredTags answers the one-row tag check: only the stored ids exist.
func withStoredTags(t *testing.T, stored ...string) *tagChecks {
	t.Helper()
	checks := &tagChecks{}
	withMockDb(t, func(query string, params ...string) ([]map[string]any, error) {
		assert.Equal(t, QueryGetOneBucket, query)
		tenantId, shardId, tagId := params[0], params[1], params[2]
		assert.Equal(t, db.GetDefaultTenantId(), tenantId)
		assert.Equal(t, strconv.Itoa(db.GetShardId(tagId)), shardId)

		checks.mu.Lock()
		checks.asked = append(checks.asked, tagId)
		checks.mu.Unlock()

		if slices.Contains(stored, tagId) {
			return []map[string]any{{"bucket_id": 7}}, nil
		}
		return nil, nil
	})
	return checks
}

// The filter asks about the tags XDAS returned and never lists the tenant.
func TestFilterByTenant_ChecksOnlyTheGivenTags(t *testing.T) {
	setupTestEnvironment()
	checks := withStoredTags(t, "tag-a", "tag-c", "tag-of-another-device")

	tags, err := filterByTenant(db.GetDefaultTenantId(), []string{"tag-c", "tag-b", "tag-a"})
	assert.NoError(t, err)
	assert.Equal(t, []string{"tag-c", "tag-a"}, tags)

	// A tag that is not found is checked once more with the XDAS prefix.
	assert.Equal(t, []string{"t_tag-b", "tag-a", "tag-b", "tag-c"}, checks.sorted())
}

// A tag id stored with the XDAS prefix is reported without it, as the tag
// list reports it.
func TestFilterByTenant_MatchesStoredIdWithPrefix(t *testing.T) {
	setupTestEnvironment()
	checks := withStoredTags(t, "t_legacy")

	tags, err := filterByTenant(db.GetDefaultTenantId(), []string{"legacy", "t_legacy"})
	assert.NoError(t, err)
	assert.Equal(t, []string{"legacy"}, tags)
	assert.Equal(t, []string{"legacy", "t_legacy", "t_t_legacy"}, checks.sorted())
}

func TestFilterByTenantWithValues_KeepsValuesOfOwnedTags(t *testing.T) {
	setupTestEnvironment()
	withStoredTags(t, "tag-a", "t_legacy")

	values, err := filterByTenantWithValues(db.GetDefaultTenantId(),
		map[string]string{"tag-a": "1", "tag-b": "2", "legacy": "3"})
	assert.NoError(t, err)
	assert.Equal(t, map[string]string{"tag-a": "1", "legacy": "3"}, values)
}

func TestFilterByTenant_NoTagsNoQueries(t *testing.T) {
	setupTestEnvironment()
	withMockDb(t, func(query string, params ...string) ([]map[string]any, error) {
		t.Errorf("unexpected query: %s", query)
		return nil, nil
	})

	tags, err := filterByTenant(db.GetDefaultTenantId(), []string{})
	assert.NoError(t, err)
	assert.NotNil(t, tags)
	assert.Empty(t, tags)

	values, err := filterByTenantWithValues(db.GetDefaultTenantId(), map[string]string{})
	assert.NoError(t, err)
	assert.NotNil(t, values)
	assert.Empty(t, values)
}

// One failed check fails the lookup: a partial answer would hide tags.
func TestFilterByTenant_ReadErrorFailsTheLookup(t *testing.T) {
	setupTestEnvironment()
	withMockDb(t, func(query string, params ...string) ([]map[string]any, error) {
		if params[2] == "tag-b" {
			return nil, errors.New("read timeout on 10.0.0.7")
		}
		return []map[string]any{{"bucket_id": 7}}, nil
	})

	tags, err := filterByTenant(db.GetDefaultTenantId(), []string{"tag-a", "tag-b", "tag-c"})
	assert.Nil(t, tags)
	if assert.ErrorIs(t, err, errTagStoreRead) {
		assert.NotContains(t, err.Error(), "10.0.0.7")
	}

	values, err := filterByTenantWithValues(db.GetDefaultTenantId(), map[string]string{"tag-a": "1", "tag-b": "2"})
	assert.Nil(t, values)
	assert.ErrorIs(t, err, errTagStoreRead)
}

// Tags are checked several at a time, never more than the worker count.
func TestFilterByTenant_ChecksTagsConcurrently(t *testing.T) {
	setupTestEnvironment()
	const workers = 4
	withWorkerCount(t, workers)
	tags := make([]string, 20)
	for i := range tags {
		tags[i] = fmt.Sprintf("tag-%d", i)
	}

	var inFlight, maxInFlight atomic.Int64
	started := make(chan struct{}, 2*len(tags))
	release := make(chan struct{})
	withMockDb(t, func(query string, params ...string) ([]map[string]any, error) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for old := maxInFlight.Load(); n > old && !maxInFlight.CompareAndSwap(old, n); old = maxInFlight.Load() {
		}
		started <- struct{}{}
		<-release
		return []map[string]any{{"bucket_id": 7}}, nil
	})

	type result struct {
		tags []string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		kept, err := filterByTenant(db.GetDefaultTenantId(), tags)
		done <- result{kept, err}
	}()

	// Once every worker is blocked inside a check, no further check can start.
	blocked := 0
	timeout := time.After(5 * time.Second)
wait:
	for blocked < workers {
		select {
		case <-started:
			blocked++
		case <-timeout:
			break wait
		}
	}
	inFlightWhenBlocked := inFlight.Load()
	close(release)
	res := <-done

	assert.Equal(t, workers, blocked, "checks started at the same time")
	assert.Equal(t, int64(workers), inFlightWhenBlocked)
	assert.Equal(t, int64(workers), maxInFlight.Load())
	assert.NoError(t, res.err)
	assert.Equal(t, tags, res.tags)
}
