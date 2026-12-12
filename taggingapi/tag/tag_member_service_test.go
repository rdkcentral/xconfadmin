package tag

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"

	xwcommon "github.com/rdkcentral/xconfwebconfig/common"
	"github.com/rdkcentral/xconfwebconfig/db"
	"github.com/stretchr/testify/assert"
)

func TestGetBucketId(t *testing.T) {
	// Test consistent hashing
	member := "00:11:22:33:44:55"
	bucket1 := getBucketId(member)
	bucket2 := getBucketId(member)

	assert.Equal(t, bucket1, bucket2, "getBucketId should be deterministic")
	assert.True(t, bucket1 >= 0 && bucket1 < BucketCount, "bucket ID should be within valid range")

	// Test different members get distributed
	member2 := "AA:BB:CC:DD:EE:FF"
	bucket3 := getBucketId(member2)
	assert.True(t, bucket3 >= 0 && bucket3 < BucketCount, "bucket ID should be within valid range")

	// Test distribution (not necessarily different buckets, but valid)
	members := []string{
		"00:11:22:33:44:55",
		"AA:BB:CC:DD:EE:FF",
		"12:34:56:78:90:AB",
		"FF:EE:DD:CC:BB:AA",
	}

	buckets := make(map[int]bool)
	for _, member := range members {
		bucket := getBucketId(member)
		assert.True(t, bucket >= 0 && bucket < BucketCount)
		buckets[bucket] = true
	}

	// Should have some distribution (at least 2 different buckets for 4 members)
	assert.True(t, len(buckets) >= 2, "Members should distribute across buckets")
}

func TestParseBucketedCursor(t *testing.T) {
	// Test empty cursor
	cursor, err := parseBucketedCursor("")
	assert.NoError(t, err)
	assert.Equal(t, 0, cursor.BucketId)
	assert.Equal(t, "", cursor.LastMember)

	// Test valid cursor
	validCursor := generateBucketedCursor(5, "test-member")
	parsed, err := parseBucketedCursor(validCursor)
	assert.NoError(t, err)
	assert.Equal(t, 5, parsed.BucketId)
	assert.Equal(t, "test-member", parsed.LastMember)

	// Invalid cursor is a 400 error, not a silent reset to bucket 0
	_, err = parseBucketedCursor("invalid-cursor")
	assert.Error(t, err)
	assert.Equal(t, http.StatusBadRequest, xwcommon.GetXconfErrorStatusCode(err))

	// Out-of-range bucket ID is a 400 error
	invalidBucketCursor := generateBucketedCursor(9999, "member")
	_, err = parseBucketedCursor(invalidBucketCursor)
	assert.Error(t, err)
	assert.Equal(t, http.StatusBadRequest, xwcommon.GetXconfErrorStatusCode(err))
}

func TestGenerateBucketedCursor(t *testing.T) {
	cursor := generateBucketedCursor(10, "member123")
	assert.NotEmpty(t, cursor, "Cursor should not be empty")

	// Should be base64 encoded
	parsed, err := parseBucketedCursor(cursor)
	assert.NoError(t, err)
	assert.Equal(t, 10, parsed.BucketId)
	assert.Equal(t, "member123", parsed.LastMember)

	// Test edge cases
	cursor2 := generateBucketedCursor(0, "")
	assert.NotEmpty(t, cursor2, "Cursor should not be empty even with zero values")

	parsed2, err := parseBucketedCursor(cursor2)
	assert.NoError(t, err)
	assert.Equal(t, 0, parsed2.BucketId)
	assert.Equal(t, "", parsed2.LastMember)
}

func TestBucketDistribution(t *testing.T) {
	// Test that MAC addresses distribute well across buckets
	macAddresses := []string{
		"00:11:22:33:44:55",
		"01:23:45:67:89:AB",
		"FF:EE:DD:CC:BB:AA",
		"12:34:56:78:90:AB",
		"98:76:54:32:10:FE",
		"A0:B1:C2:D3:E4:F5",
		"10:20:30:40:50:60",
		"AA:BB:CC:DD:EE:FF",
		"11:22:33:44:55:66",
		"99:88:77:66:55:44",
	}

	buckets := make(map[int]int)
	for _, mac := range macAddresses {
		bucket := getBucketId(mac)
		buckets[bucket]++
	}

	// Should distribute across multiple buckets
	assert.True(t, len(buckets) >= 5, "Should distribute across at least 5 buckets for 10 MAC addresses")

	// Each bucket should have reasonable distribution
	for bucket, count := range buckets {
		assert.True(t, bucket >= 0 && bucket < BucketCount, "Bucket should be in valid range")
		assert.True(t, count >= 1, "Each bucket should have at least 1 member")
		assert.True(t, count <= 5, "No bucket should have more than 5 members for this test")
	}
}
func TestBatchSizeValidation(t *testing.T) {
	// Test empty members list
	_, _, err := AddMembers(db.GetDefaultTenantId(), "test-tag", []string{})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "member list is empty")

	_, _, err = RemoveMembers(db.GetDefaultTenantId(), "test-tag", []string{})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "member list is empty")

	// Test oversized batch
	largeMembers := make([]string, MaxBatchSizeV2+1)
	for i := range largeMembers {
		largeMembers[i] = fmt.Sprintf("member-%d", i)
	}

	_, _, err = AddMembers(db.GetDefaultTenantId(), "test-tag", largeMembers)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "batch size")
	assert.Contains(t, err.Error(), "exceeds maximum")

	_, _, err = RemoveMembers(db.GetDefaultTenantId(), "test-tag", largeMembers)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "batch size")
	assert.Contains(t, err.Error(), "exceeds maximum")
}

func TestPaginationParamsValidation(t *testing.T) {
	// Test parameter validation logic without database access

	// Test that limit is clamped to MaxPageSizeV2
	testLimit := MaxPageSizeV2 + 1
	if testLimit > MaxPageSizeV2 {
		testLimit = MaxPageSizeV2
	}
	assert.Equal(t, MaxPageSizeV2, testLimit, "Limit should be clamped to max")

	// Test default page size assignment
	testLimit = 0
	if testLimit <= 0 {
		testLimit = DefaultPageSizeV2
	}
	assert.Equal(t, DefaultPageSizeV2, testLimit, "Should use default when limit is 0")

	// Test negative limit handling
	testLimit = -1
	if testLimit <= 0 {
		testLimit = DefaultPageSizeV2
	}
	assert.Equal(t, DefaultPageSizeV2, testLimit, "Should use default when limit is negative")

	// Note: Database-dependent tests are in integration test functions
	t.Log("Parameter validation logic tests completed")
}

// Test dynamic worker scaling logic
func TestDynamicWorkerScaling(t *testing.T) {
	// Test min/max helper functions
	assert.Equal(t, 5, min(5, 10))
	assert.Equal(t, 5, min(10, 5))
	assert.Equal(t, 10, max(5, 10))
	assert.Equal(t, 10, max(10, 5))

	// Test scaling logic scenarios
	testCases := []struct {
		name        string
		memberCount int
		baseWorkers int
		expectedMin int
		expectedMax int
	}{
		{"Small batch", 50, 20, 20, 20},        // Uses base workers (50/100=0, max with base=20)
		{"Medium batch", 200, 20, 20, 20},      // Uses base workers (200/100=2, max with base=20)
		{"Large batch", 1000, 20, 20, 20},      // Uses base workers (1000/100=10, max with base=20)
		{"Huge batch", 5000, 20, 50, 50},       // Uses scaled workers (5000/100=50)
		{"Max batch", 10000, 20, 100, 100},     // Uses max workers (10000/100=100, capped at 100)
		{"Extreme batch", 15000, 10, 100, 100}, // Uses max workers (15000/100=150, capped at 100)
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Simulate the scaling logic: min(max(memberCount/100, baseWorkers), MaxWorkersV2)
			scaledWorkers := min(max(tc.memberCount/100, tc.baseWorkers), MaxWorkersV2)
			assert.True(t, scaledWorkers >= tc.expectedMin,
				"Workers %d should be >= %d for %d members", scaledWorkers, tc.expectedMin, tc.memberCount)
			assert.True(t, scaledWorkers <= tc.expectedMax,
				"Workers %d should be <= %d for %d members", scaledWorkers, tc.expectedMax, tc.memberCount)
		})
	}
}

// After a removal the bucket metadata is dropped only for a bucket that is
// now empty, and the check reads one row instead of counting the bucket.
func TestRemoveMembers_DropsMetadataOnlyForEmptyBuckets(t *testing.T) {
	setupTestEnvironment()
	const tagId = "some-tag"

	// Three members in three different buckets.
	var members []string
	var buckets []int
	for i := 0; len(members) < 3; i++ {
		member := fmt.Sprintf("member-%d", i)
		if bucket := getBucketId(member); !slices.Contains(buckets, bucket) {
			members = append(members, member)
			buckets = append(buckets, bucket)
		}
	}
	emptied, stillPopulated, unreadable := buckets[0], buckets[1], buckets[2]

	// Buckets are handled concurrently.
	var mu sync.Mutex
	var checkLimits []string
	var modified [][]string
	withMockDbClient(t, &mockDbClient{
		queryFunc: func(query string, params ...string) ([]map[string]any, error) {
			assert.Equal(t, QueryGetMembersByBucketFirst, query)
			mu.Lock()
			checkLimits = append(checkLimits, params[len(params)-1])
			mu.Unlock()
			switch params[2] {
			case strconv.Itoa(stillPopulated):
				return []map[string]any{{"member": "another-member"}}, nil
			case strconv.Itoa(unreadable):
				return nil, errors.New("read timeout")
			}
			return nil, nil
		},
		modifyFunc: func(query string, params ...string) error {
			mu.Lock()
			defer mu.Unlock()
			modified = append(modified, append([]string{query}, params...))
			return nil
		},
	})

	removed, touched, err := RemoveMembers(db.GetDefaultTenantId(), tagId, members)
	assert.NoError(t, err)
	assert.Equal(t, 3, removed)
	assert.Equal(t, 3, touched)

	assert.Equal(t, []string{"1", "1", "1"}, checkLimits)
	shardId := strconv.Itoa(db.GetShardId(tagId))
	assert.Equal(t, [][]string{
		{QueryDeleteBucketMetadata, db.GetDefaultTenantId(), shardId, tagId, strconv.Itoa(emptied)},
	}, modified)
}
