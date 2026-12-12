package tag

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rdkcentral/xconfwebconfig/db"

	"github.com/stretchr/testify/assert"
)

func withWorkerCount(t *testing.T, workers int) {
	t.Helper()
	config := GetTagApiConfig()
	old := config.WorkerCount
	config.WorkerCount = workers
	t.Cleanup(func() { config.WorkerCount = old })
}

func testMembers(n int) ([]string, map[int][]string) {
	members := make([]string, n)
	byBucket := make(map[int][]string)
	for i := range members {
		members[i] = fmt.Sprintf("member-%d", i)
		bucket := getBucketId(members[i])
		byBucket[bucket] = append(byBucket[bucket], members[i])
	}
	return members, byBucket
}

// The bucket a member batch writes to.
func batchBucket(batch *mockBatch) int {
	bucket, _ := strconv.Atoi(batch.args[0][2].(string))
	return bucket
}

// A bulk add writes several buckets at a time, never more than the worker
// count, and writes every bucket exactly once.
func TestAddMembers_WritesBucketsConcurrently(t *testing.T) {
	setupTestEnvironment()
	const workers = 4
	withWorkerCount(t, workers)
	members, byBucket := testMembers(300)

	var inFlight, maxInFlight atomic.Int64
	started := make(chan struct{}, len(members))
	release := make(chan struct{})
	var mu sync.Mutex
	written := make(map[int]int)
	withMockDbClient(t, &mockDbClient{
		execBatchFn: func(batch *mockBatch) error {
			n := inFlight.Add(1)
			defer inFlight.Add(-1)
			for old := maxInFlight.Load(); n > old && !maxInFlight.CompareAndSwap(old, n); old = maxInFlight.Load() {
			}
			started <- struct{}{}
			<-release

			mu.Lock()
			defer mu.Unlock()
			written[batchBucket(batch)] += batch.Size() - 1 // the last statement is the bucket metadata
			return nil
		},
	})

	type result struct {
		stored, touched int
		err             error
	}
	done := make(chan result, 1)
	go func() {
		stored, touched, err := AddMembers(db.GetDefaultTenantId(), "some-tag", members)
		done <- result{stored, touched, err}
	}()

	// Once every worker is blocked inside a batch, no further batch can start.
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

	assert.Equal(t, workers, blocked, "batches started at the same time")
	assert.Equal(t, int64(workers), inFlightWhenBlocked)
	assert.NoError(t, res.err)
	assert.Equal(t, len(members), res.stored)
	assert.Equal(t, len(byBucket), res.touched)
	assert.Equal(t, int64(workers), maxInFlight.Load())
	assert.Len(t, written, len(byBucket))
	for bucket, bucketMembers := range byBucket {
		assert.Equal(t, len(bucketMembers), written[bucket], "bucket %d", bucket)
	}
}

// A failed bucket is counted and reported, and the other buckets are still
// written.
func TestAddMembers_ReportsFailedBuckets(t *testing.T) {
	setupTestEnvironment()
	members, byBucket := testMembers(300)
	failedBuckets, failedMembers := 0, 0
	for bucket, bucketMembers := range byBucket {
		if bucket%2 == 1 {
			failedBuckets++
			failedMembers += len(bucketMembers)
		}
	}

	withMockDbClient(t, &mockDbClient{
		execBatchFn: func(batch *mockBatch) error {
			if batchBucket(batch)%2 == 1 {
				return errors.New("write timeout")
			}
			return nil
		},
	})

	stored, touched, err := AddMembers(db.GetDefaultTenantId(), "some-tag", members)
	assert.Equal(t, len(members)-failedMembers, stored)
	assert.Equal(t, len(byBucket), touched)
	assert.ErrorContains(t, err, fmt.Sprintf("failed to add %d/%d members (%d/%d buckets failed",
		failedMembers, len(members), failedBuckets, len(byBucket)))
	assert.ErrorContains(t, err, "write timeout")
}

// Buckets are removed concurrently, but the steps of one bucket stay in
// order: delete, emptiness check, metadata cleanup.
func TestRemoveMembers_KeepsStepOrderPerBucket(t *testing.T) {
	setupTestEnvironment()
	members, byBucket := testMembers(300)

	var mu sync.Mutex
	steps := make(map[int][]string)
	record := func(bucket string, step string) {
		id, _ := strconv.Atoi(bucket)
		mu.Lock()
		defer mu.Unlock()
		steps[id] = append(steps[id], step)
	}
	withMockDbClient(t, &mockDbClient{
		execBatchFn: func(batch *mockBatch) error {
			record(batch.args[0][2].(string), "delete")
			return nil
		},
		queryFunc: func(query string, params ...string) ([]map[string]any, error) {
			record(params[2], "check")
			return nil, nil
		},
		modifyFunc: func(query string, params ...string) error {
			assert.Equal(t, QueryDeleteBucketMetadata, query)
			record(params[3], "cleanup")
			return nil
		},
	})

	removed, touched, err := RemoveMembers(db.GetDefaultTenantId(), "some-tag", members)
	assert.NoError(t, err)
	assert.Equal(t, len(members), removed)
	assert.Equal(t, len(byBucket), touched)
	assert.Len(t, steps, len(byBucket))
	for bucket := range byBucket {
		assert.Equal(t, []string{"delete", "check", "cleanup"}, steps[bucket], "bucket %d", bucket)
	}
}
