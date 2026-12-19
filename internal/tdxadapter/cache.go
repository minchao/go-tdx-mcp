package tdxadapter

import (
	"container/list"
	"reflect"
	"sync"
	"time"
)

const defaultCacheMaxBytes int64 = 64 * 1024 * 1024 // 64 MiB

type cacheEntry struct {
	key       string
	value     any
	size      int64
	expiresAt time.Time
}

// ttlLRUCache is a byte-bounded, concurrency-safe LRU cache with per-entry TTL.
type ttlLRUCache struct {
	mu           sync.Mutex
	maxBytes     int64
	currentBytes int64
	ll           *list.List
	items        map[string]*list.Element
	now          func() time.Time
}

func newTTLLRUCache(maxBytes int64) *ttlLRUCache {
	if maxBytes <= 0 {
		maxBytes = defaultCacheMaxBytes
	}
	return &ttlLRUCache{
		maxBytes: maxBytes,
		ll:       list.New(),
		items:    make(map[string]*list.Element),
		now:      time.Now,
	}
}

func (c *ttlLRUCache) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.items[key]
	if !ok {
		return nil, false
	}

	entry := elem.Value.(*cacheEntry)
	if !c.now().Before(entry.expiresAt) {
		c.removeElementLocked(elem)
		return nil, false
	}

	c.ll.MoveToFront(elem)
	return entry.value, true
}

func (c *ttlLRUCache) Set(key string, value any, ttl time.Duration) {
	if ttl <= 0 {
		return
	}

	entrySize := int64(len(key)) + estimateSize(value) + 64
	if entrySize > c.maxBytes {
		// Single item exceeds entire cache budget; skip caching to avoid thrashing.
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	expiresAt := c.now().Add(ttl)
	if elem, ok := c.items[key]; ok {
		c.ll.MoveToFront(elem)
		entry := elem.Value.(*cacheEntry)
		c.currentBytes -= entry.size
		entry.value = value
		entry.size = entrySize
		entry.expiresAt = expiresAt
		c.currentBytes += entrySize
	} else {
		entry := &cacheEntry{
			key:       key,
			value:     value,
			size:      entrySize,
			expiresAt: expiresAt,
		}
		elem := c.ll.PushFront(entry)
		c.items[key] = elem
		c.currentBytes += entrySize
	}

	for c.currentBytes > c.maxBytes {
		oldest := c.ll.Back()
		if oldest == nil {
			break
		}
		c.removeElementLocked(oldest)
	}
}

func (c *ttlLRUCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

func (c *ttlLRUCache) Bytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.currentBytes
}

func (c *ttlLRUCache) removeElementLocked(elem *list.Element) {
	c.ll.Remove(elem)
	entry := elem.Value.(*cacheEntry)
	c.currentBytes -= entry.size
	delete(c.items, entry.key)
}

// estimateSize approximates the in-memory footprint in bytes of a Go value.
func estimateSize(v any) int64 {
	if v == nil {
		return 0
	}
	return estimateReflectSize(reflect.ValueOf(v), 0)
}

func estimateReflectSize(v reflect.Value, depth int) int64 {
	if !v.IsValid() || depth > 12 {
		return 0
	}
	switch v.Kind() {
	case reflect.Bool, reflect.Int8, reflect.Uint8:
		return 1
	case reflect.Int16, reflect.Uint16:
		return 2
	case reflect.Int32, reflect.Uint32, reflect.Float32:
		return 4
	case reflect.Int, reflect.Uint, reflect.Int64, reflect.Uint64, reflect.Float64, reflect.Uintptr:
		return 8
	case reflect.String:
		return 16 + int64(v.Len())
	case reflect.Pointer:
		if v.IsNil() {
			return 8
		}
		return 8 + estimateReflectSize(v.Elem(), depth+1)
	case reflect.Interface:
		if v.IsNil() {
			return 16
		}
		return 16 + estimateReflectSize(v.Elem(), depth+1)
	case reflect.Slice:
		if v.IsNil() {
			return 24
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return 24 + int64(v.Len())
		}
		total := int64(24)
		for i := range v.Len() {
			total += estimateReflectSize(v.Index(i), depth+1)
		}
		return total
	case reflect.Array:
		var total int64
		for i := range v.Len() {
			total += estimateReflectSize(v.Index(i), depth+1)
		}
		return total
	case reflect.Map:
		if v.IsNil() {
			return 8
		}
		total := int64(48)
		iter := v.MapRange()
		for iter.Next() {
			total += 16 + estimateReflectSize(iter.Key(), depth+1) + estimateReflectSize(iter.Value(), depth+1)
		}
		return total
	case reflect.Struct:
		var total int64
		for i := range v.NumField() {
			total += estimateReflectSize(v.Field(i), depth+1)
		}
		return total
	default:
		return 16
	}
}
