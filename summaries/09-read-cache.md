# Read cache

**Spec:** 1.5. **Grade:** 7. **Packages:** `internal/lru`, used by `internal/engine`.

Keeps recently read records in memory, so that repeated reads of the same key do not search the SSTables again.

## Must have

- The **LRU** algorithm. [S 1.5]
- A maximum size set by the user. [S 1.5]
- **No outdated versions** of data. [S 1.5]
- Correct updating on **every read operation**. [S 1.5]
- A position **after the Memtable and before the SSTables** in the read path. [S RP]
- Fast lookup, insert and eviction, ideally O(1). [L10 p10]

## Must not

- No checking the cache before the Memtable. The Memtable always has the newer version. [S RP]
- No outdated value after a `PUT` or a `DELETE`. [S 1.5]
- No growing past the configured size. [S 1.5, L10 p10]
- No other eviction policy. LFU, FIFO, random and TTL are in the lecture only for comparison. [S 1.5, L10 p11]
- No saving to disk. The cache starts empty after every restart. [L10 p7]
- No merging with the block cache. That one stores **blocks** for the Block manager; this one stores **records** for the engine. [S 1.5, 1.6]
- No third-party LRU package. LRU is graded material. [R]

## Structure

Two structures work together: [L10 p14]

```text
hash map: key --> list node

most recently used                              least recently used
   [ k7 ] <--> [ k2 ] <--> [ k9 ] <--> ... <--> [ k4 ]
                                                   ^
                                               evicted first
```

- The **hash map** finds an entry in O(1).
- The **doubly linked list** keeps the order of use and allows removal from the middle in O(1).

Each entry holds the key and its record.

**Size.** The code measures it in KB (`cache_size_kb`), while the README on `main` counts records. Pick one. With KB, count the key and value bytes, and evict as many entries as needed to make room. A record larger than the whole cache is simply not cached.

## Data flow: read

```text
GET key --> Memtables --found--> answer (the cache is not used)
               |
              miss
               v
          read cache --hit--> move to front --> answer
               |
              miss
               v
           SSTables --found--> put in cache (evict if full) --> answer
               |
              miss
               v
          "not found"
```

1. The Memtables did not have the key.
2. Look it up in the cache. On a hit, move the entry to the front of the list and return it. A read counts as a use.
3. On a miss, search the SSTables.
4. If a live record is found, put it in the cache **before** returning it to the user. [L10 p21]
5. If the cache is over its limit, remove entries from the back of the list.

## Data flow: write

```text
PUT / DELETE --> WAL --> Memtable --> remove or update the key in the cache
```

This step is easy to miss, because the error shows up only later:

1. `GET(a)` reads `1` from an SSTable. The cache now holds `a = 1`.
2. `PUT(a, 2)` goes to the Memtable. The cache still holds `a = 1`.
3. `GET(a)` returns `2`, because the Memtable is checked first. All seems well.
4. The Memtable is flushed and emptied.
5. `GET(a)` misses the Memtable, hits the cache and returns the **outdated `1`**.

Updating or removing the cached entry in step 2 prevents this. The README allows both. [T] Removing is simpler. Updating keeps the key ready for the next read, but it should apply only to keys that are already cached.

`DELETE` has the same problem: without this step, a deleted key would come back after a flush.

## Edge cases

- **Tombstone in an SSTable.** The answer is "not found". Do not cache it as a normal value. If you want to cache the fact that the key is deleted, store the whole record and check its flag on a hit.
- **Shared memory.** Return a copy of the value, or make sure that nobody changes the returned slice.
- **System records.** The token bucket record must not reach the user through the cache. [S 2.2]

## Done when

- [ ] A second `GET` of a key from an SSTable reads nothing from the disk
- [ ] The five-step scenario above returns `2`
- [ ] The same scenario with `DELETE` returns "not found"
- [ ] With room for 3 entries, reading a, b, c, a, d removes `b`
- [ ] The size never goes over the limit
