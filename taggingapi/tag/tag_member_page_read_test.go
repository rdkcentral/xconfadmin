package tag

import (
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"sync"
	"testing"

	"github.com/rdkcentral/xconfwebconfig/db"

	"github.com/stretchr/testify/assert"
)

// fakeTagStore serves one tag's buckets and records which were read.
type fakeTagStore struct {
	buckets     map[int][]string // members sorted within a bucket
	failBuckets map[int]bool
	failResume  map[int]bool // fail only reads that continue inside the bucket

	mu          sync.Mutex
	queries     int
	memberRows  int // member rows returned by the store
	bucketsRead map[int]bool
}

func newFakeTagStore(buckets map[int][]string) *fakeTagStore {
	return &fakeTagStore{buckets: buckets, bucketsRead: map[int]bool{}}
}

// sizedTagStore builds one bucket per size, in bucket order.
func sizedTagStore(sizes []int) *fakeTagStore {
	buckets := make(map[int][]string, len(sizes))
	for b, size := range sizes {
		members := make([]string, size)
		for i := range members {
			members[i] = fmt.Sprintf("b%03d-m%05d", b, i)
		}
		buckets[b] = members
	}
	return newFakeTagStore(buckets)
}

// uniformTagStore builds bucketCount buckets of perBucket members each.
func uniformTagStore(bucketCount int, perBucket int) *fakeTagStore {
	sizes := make([]int, bucketCount)
	for i := range sizes {
		sizes[i] = perBucket
	}
	return sizedTagStore(sizes)
}

// hashedTagStore spreads members over the buckets the way a hash would.
func hashedTagStore(members int) *fakeTagStore {
	random := rand.New(rand.NewSource(1))
	sizes := make([]int, BucketCount)
	for i := 0; i < members; i++ {
		sizes[random.Intn(BucketCount)]++
	}
	return sizedTagStore(sizes)
}

func (s *fakeTagStore) install(t *testing.T) {
	t.Helper()
	setupTestEnvironment()
	withMockDb(t, s.query)
}

func (s *fakeTagStore) query(query string, params ...string) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries++

	if isMetadataQuery(query) {
		ids := make([]int, 0, len(s.buckets))
		for id := range s.buckets {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		rows := make([]map[string]any, len(ids))
		for i, id := range ids {
			rows[i] = map[string]any{"bucket_id": id}
		}
		return rows, nil
	}

	bucketId, _ := strconv.Atoi(params[2])
	s.bucketsRead[bucketId] = true
	if s.failBuckets[bucketId] {
		return nil, errors.New("read timeout")
	}

	members := s.buckets[bucketId]
	if query == QueryGetMembersByBucket {
		if s.failResume[bucketId] {
			return nil, errors.New("read timeout")
		}
		after := params[3]
		members = members[sort.SearchStrings(members, after+"\x00"):]
	}
	limit, _ := strconv.Atoi(params[len(params)-1])
	if len(members) > limit {
		members = members[:limit]
	}
	s.memberRows += len(members)
	rows := make([]map[string]any, len(members))
	for i, member := range members {
		rows[i] = map[string]any{"member": member}
	}
	return rows, nil
}

// expected returns every member in the order a full walk delivers them.
func (s *fakeTagStore) expected() []string {
	ids := make([]int, 0, len(s.buckets))
	for id := range s.buckets {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	var all []string
	for _, id := range ids {
		all = append(all, s.buckets[id]...)
	}
	return all
}

func (s *fakeTagStore) readCount() (queries int, buckets int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queries, len(s.bucketsRead)
}

func (s *fakeTagStore) rowsRead() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memberRows
}

// walkAllPages reads every page and checks each page's member rows against
// maxRows(members returned).
func walkAllPages(t *testing.T, store *fakeTagStore, limit int, maxRows func(returned int) int) []string {
	t.Helper()
	var all []string
	cursor := ""
	for page := 0; ; page++ {
		if page > 100000 {
			t.Fatal("pagination did not terminate")
		}
		rowsBefore := store.rowsRead()
		resp, _, err := GetMembersPaginated(db.GetDefaultTenantId(), "some-tag", limit, cursor)
		if !assert.NoError(t, err) {
			t.FailNow()
		}
		assert.LessOrEqual(t, len(resp.Data), limit)
		if rows := store.rowsRead() - rowsBefore; rows > maxRows(len(resp.Data)) {
			t.Fatalf("page %d fetched %d member rows to return %d", page, rows, len(resp.Data))
		}
		all = append(all, resp.Data...)
		if !resp.HasMore {
			return all
		}
		cursor = resp.NextCursor
	}
}

// speculativeReadBound is the most member rows one read may fetch for any
// bucket sizes: the members it returns plus the capped read-ahead.
func speculativeReadBound(limit int) int {
	return 3*limit + getReadWorkerCount()
}

// A page reads about as many buckets as it needs, not the rest of the tag.
func TestGetMembersPaginated_ReadsOnlyBucketsThePageNeeds(t *testing.T) {
	store := uniformTagStore(BucketCount, 100)
	store.install(t)

	resp, stats, err := GetMembersPaginated(db.GetDefaultTenantId(), "some-tag", 1000, "")
	assert.NoError(t, err)
	assert.Len(t, resp.Data, 1000)
	assert.True(t, resp.HasMore)

	queries, bucketsRead := store.readCount()
	assert.Equal(t, 10, bucketsRead)
	assert.Equal(t, 1000, store.rowsRead())
	assert.Equal(t, queries, stats.Queries)
}

// A small page of a dense tag is served from its first bucket alone.
func TestGetMembersPaginated_SmallPageReadsOneBucket(t *testing.T) {
	store := uniformTagStore(BucketCount, 100)
	store.install(t)

	resp, _, err := GetMembersPaginated(db.GetDefaultTenantId(), "some-tag", 50, "")
	assert.NoError(t, err)
	assert.Len(t, resp.Data, 50)

	_, bucketsRead := store.readCount()
	assert.Equal(t, 1, bucketsRead)
}

func TestGetMembersPaginated_FullWalkReturnsEachMemberOnce(t *testing.T) {
	uneven := map[int][]string{
		0:   {"a1", "a2", "a3"},
		3:   {},
		4:   {"b1"},
		17:  {"c1", "c2", "c3", "c4", "c5", "c6", "c7"},
		18:  {},
		500: {"d1", "d2"},
		999: {},
	}
	shapes := map[string]func() *fakeTagStore{
		"uneven with empty buckets": func() *fakeTagStore { return newFakeTagStore(uneven) },
		"uniform":                   func() *fakeTagStore { return uniformTagStore(60, 25) },
		"sparse":                    func() *fakeTagStore { return uniformTagStore(200, 1) },
	}

	for name, build := range shapes {
		for _, limit := range []int{1, 2, 7, 25, 50, 333, 100000} {
			t.Run(fmt.Sprintf("%s limit %d", name, limit), func(t *testing.T) {
				store := build()
				store.install(t)
				bound := func(int) int { return speculativeReadBound(limit) }
				assert.Equal(t, store.expected(), walkAllPages(t, store, limit, bound))
			})
		}
	}
}

// What one page costs on a tag of 1,000 buckets with 2,400 members each.
// Rows are member rows fetched. Each bucket read takes one query, whatever
// the page size.
func TestGetMembersPaginated_PageCost(t *testing.T) {
	const perBucket = 2400
	cases := []struct {
		name       string
		limit      int
		cursor     string
		first      int // position of the page's first member in the tag
		rows       int
		buckets    int
		nextCursor string
	}{
		{"first page", 500, "",
			0, 501, 1, generateBucketedCursor(0, "b000-m00499")},
		{"cursor leaves one member in its bucket", 500, generateBucketedCursor(0, "b000-m02398"),
			2399, 501, 2, generateBucketedCursor(1, "b001-m00498")},
		{"cursor bucket has nothing left", 500, generateBucketedCursor(0, "b000-m02399"),
			2400, 501, 2, generateBucketedCursor(1, "b001-m00499")},
		{"cursor bucket holds exactly the page", 500, generateBucketedCursor(0, "b000-m01899"),
			1900, 500, 1, generateBucketedCursor(1, "")},
		{"cursor at a bucket start", 500, generateBucketedCursor(1, ""),
			2400, 501, 1, generateBucketedCursor(1, "b001-m00499")},
		{"page is exactly one bucket", perBucket, "",
			0, 2400, 1, generateBucketedCursor(1, "")},
		{"large page inside one bucket", 1500, "",
			0, 1501, 1, generateBucketedCursor(0, "b000-m01499")},
		{"large page from a cursor inside one bucket", 1500, generateBucketedCursor(0, "b000-m00499"),
			500, 1501, 1, generateBucketedCursor(0, "b000-m01999")},
		{"page crosses buckets", 5000, "",
			0, 5001, 3, generateBucketedCursor(2, "b002-m00199")},
		{"large page from a nearly read bucket", 10000, generateBucketedCursor(0, "b000-m02398"),
			2399, 10001, 6, generateBucketedCursor(5, "b005-m00398")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := uniformTagStore(BucketCount, perBucket)
			store.install(t)

			resp, stats, err := GetMembersPaginated(db.GetDefaultTenantId(), "some-tag", tc.limit, tc.cursor)
			assert.NoError(t, err)
			assert.Equal(t, store.expected()[tc.first:tc.first+tc.limit], resp.Data)
			assert.True(t, resp.HasMore)
			assert.Equal(t, tc.nextCursor, resp.NextCursor)

			queries, bucketsRead := store.readCount()
			assert.Equal(t, tc.rows, store.rowsRead(), "member rows fetched")
			assert.Equal(t, tc.buckets, bucketsRead, "buckets read")
			assert.Equal(t, tc.buckets+1, queries, "one query per bucket plus the bucket listing")
			assert.Equal(t, queries, stats.Queries)
		})
	}
}

// With even buckets a page fetches its members and one look-ahead row.
func TestGetMembersPaginated_EvenBucketsFetchOnlyThePage(t *testing.T) {
	for _, limit := range []int{1, 7, 250, 333, 1000, 4000, 100000} {
		t.Run(fmt.Sprintf("limit %d", limit), func(t *testing.T) {
			store := uniformTagStore(60, 250)
			store.install(t)
			lookAhead := func(returned int) int { return returned + 1 }
			assert.Equal(t, store.expected(), walkAllPages(t, store, limit, lookAhead))
		})
	}
}

// Whatever the bucket sizes, a page returns the right members and its
// read-ahead stays within a fixed multiple of the page size.
func TestGetMembersPaginated_UnevenBucketsStayWithinReadBound(t *testing.T) {
	dense := func(first ...int) []int {
		sizes := append([]int{}, first...)
		for len(sizes) < 40 {
			sizes = append(sizes, 2400)
		}
		return sizes
	}
	alternating := make([]int, 40)
	growing := make([]int, 40)
	for i := range alternating {
		alternating[i] = 1 + 2399*(i%2)
		growing[i] = 1 << min(i, 12)
	}
	shapes := map[string]func() *fakeTagStore{
		"small first bucket":      func() *fakeTagStore { return sizedTagStore(dense(5)) },
		"empty first buckets":     func() *fakeTagStore { return sizedTagStore(dense(0, 0, 0)) },
		"tiny and large buckets":  func() *fakeTagStore { return sizedTagStore(alternating) },
		"growing buckets":         func() *fakeTagStore { return sizedTagStore(growing) },
		"sparse hashed members":   func() *fakeTagStore { return hashedTagStore(3000) },
		"moderate hashed members": func() *fakeTagStore { return hashedTagStore(30000) },
	}

	for name, build := range shapes {
		for _, limit := range []int{7, 500, 5000} {
			t.Run(fmt.Sprintf("%s limit %d", name, limit), func(t *testing.T) {
				store := build()
				store.install(t)
				bound := func(int) int { return speculativeReadBound(limit) }
				assert.Equal(t, store.expected(), walkAllPages(t, store, limit, bound))
			})
		}
	}
}

// A read-ahead bucket larger than its cap is still returned whole, and a
// failing read-ahead bucket the page does not reach does not fail the page.
func TestGetMembersPaginated_LargeBucketInsideReadAhead(t *testing.T) {
	sizes := make([]int, 20)
	for i := range sizes {
		sizes[i] = 100
	}
	sizes[3] = 600

	store := sizedTagStore(sizes)
	store.failBuckets = map[int]bool{8: true}
	store.install(t)

	resp, _, err := GetMembersPaginated(db.GetDefaultTenantId(), "some-tag", 1000, "")
	assert.NoError(t, err)
	assert.Equal(t, store.expected()[:1000], resp.Data)
	assert.Equal(t, generateBucketedCursor(5, ""), resp.NextCursor)
	assert.LessOrEqual(t, store.rowsRead(), speculativeReadBound(1000))

	store = sizedTagStore(sizes)
	store.failResume = map[int]bool{3: true}
	store.install(t)

	resp, _, err = GetMembersPaginated(db.GetDefaultTenantId(), "some-tag", 1000, "")
	assert.Nil(t, resp)
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "bucket 3")
	}
}

// A failing bucket the page does not reach must not fail the page.
func TestGetMembersPaginated_FailureBeyondThePageIsNotRead(t *testing.T) {
	store := uniformTagStore(BucketCount, 100)
	store.failBuckets = map[int]bool{BucketCount - 1: true}
	store.install(t)

	resp, _, err := GetMembersPaginated(db.GetDefaultTenantId(), "some-tag", 1000, "")
	assert.NoError(t, err)
	assert.Len(t, resp.Data, 1000)
}

func TestGetMembersPaginated_FailureInsideThePageFailsIt(t *testing.T) {
	store := uniformTagStore(BucketCount, 100)
	store.failBuckets = map[int]bool{5: true}
	store.install(t)

	resp, _, err := GetMembersPaginated(db.GetDefaultTenantId(), "some-tag", 1000, "")
	assert.Nil(t, resp)
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "bucket 5")
	}
}

// Both non-paginated reads stop at the response cap and report truncation.
func TestNonPaginatedReads_KeepTheResponseCap(t *testing.T) {
	reads := map[string]func(string, string) ([]string, bool, ReadStats, error){
		"non-paginated": GetMembersNonPaginated,
		"get tag by id": GetTagById,
	}
	for name, read := range reads {
		t.Run(name+" over the cap", func(t *testing.T) {
			store := uniformTagStore(BucketCount, 200)
			store.install(t)

			members, truncated, stats, err := read(db.GetDefaultTenantId(), "some-tag")
			assert.NoError(t, err)
			assert.True(t, truncated)
			assert.Equal(t, store.expected()[:MaxMembersInTagResponse], members)

			queries, bucketsRead := store.readCount()
			assert.Equal(t, MaxMembersInTagResponse/200, bucketsRead)
			assert.LessOrEqual(t, store.rowsRead(), MaxMembersInTagResponse+1)
			assert.Equal(t, bucketsRead+1, queries, "one query per bucket plus the bucket listing")
			assert.Equal(t, queries, stats.Queries)
		})

		t.Run(name+" under the cap", func(t *testing.T) {
			store := uniformTagStore(300, 10)
			store.install(t)

			members, truncated, _, err := read(db.GetDefaultTenantId(), "some-tag")
			assert.NoError(t, err)
			assert.False(t, truncated)
			assert.Equal(t, store.expected(), members)
			assert.Equal(t, 3000, store.rowsRead())
		})
	}
}
