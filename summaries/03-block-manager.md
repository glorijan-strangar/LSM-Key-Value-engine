# Block manager and block cache

**Spec:** 1.6. **Grade:** 6. **Packages:** `internal/blockmanager`, `internal/lru`.

The only layer that touches file content. Everything above it works with whole blocks addressed by file path and block number.

## Must have

**Block manager**

- A **read** operation that takes a file path and a block number. [S 1.6]
- A **write** operation that takes a file path, a block number and the block content. [S 1.6]
- Block size of **4 KB, 8 KB or 16 KB**, from the config. [S 1.6]
- Block size is a multiple of the disk page size, usually 4 KB. [S 1.6, L4 p21]

**Block cache**

- Checked **before** the disk on every read. [S 1.6]
- Filled after a miss: read from disk, put in the cache, return the content. [S 1.6]
- On a write, the disk is updated, and the cached copy is updated **only if the block was already cached**. [S 1.6]
- **LRU** eviction. [S 1.6]
- Size set in the config. [S 1.6]

## Must not

- No other package may open, read or write WAL or SSTable files. [S 1.6]
- No partial-block reads or writes. One block is the smallest unit. [S 1.6]
- No loading a whole file with `os.ReadFile` and slicing it into blocks. [S 1.6]
- No `mmap`. [S 1.6, L4 p28]
- No eviction policy other than LRU. LFU, FIFO and random appear in the lectures only for comparison. [S 1.6, L10 p11]
- A write must not add a new block to the cache. [S 1.6]
- The block cache is not the read cache (1.5). They are two components with separate sizes. [S 1.5, 1.6]

Listing a directory, creating it, and deleting or renaming a file do not access file content, so they may stay outside the Block manager.

## Structure

- **Block address:** `(path, block number)`. This is also the cache key.
- **Position on disk:** `block number * block size in bytes`. The config value is in KB, so convert it once at the start. Use a 64-bit offset.
- **LRU cache:** a hash map from key to list node, plus a doubly linked list ordered by last use. Lookup, insert and evict are all O(1). [L10 p14]
- **Capacity:** `block_cache_size_kb / block_size_kb` blocks. With the defaults, 4096 / 4 = 1024 blocks.

The same generic LRU implementation can serve both caches. [T]

**About `container/list`:** the specification bans serialization libraries, not this one. Writing the list by hand is safer at defense, since LRU is itself a graded algorithm. [R]

## Data flow: read

```text
ReadBlock(path, n)
      |
      v
  in block cache? --yes--> mark as most recently used --> return copy
      |
      no
      v
  read one block from disk at n * blockSize
      |
      v
  put in cache (evict the least recently used if full)
      |
      v
  return content
```

## Data flow: write

```text
WriteBlock(path, n, data)
      |
      v
  len(data) == blockSize? --no--> error
      |
      yes
      v
  write to disk at n * blockSize
      |
      v
  already in block cache? --yes--> replace the cached copy
      |
      v
  return, after a sync if the caller needs durability
```

Write to disk first and update the cache second. If the disk write fails, the cache must not hold content that the disk does not have.

## Byte stream on top of blocks

Data, Index and Summary entries have variable length and can cross a block boundary. A small reader and writer on top of the Block manager hides this. [T]

- **Writer:** collects bytes in a one-block buffer, writes the block when it is full, and pads the last block with zeros.
- **Reader:** for byte offset `o`, reads block `o / blockSize`, starts at `o % blockSize`, and moves to the next block when it reaches the end.

**Example** with 4096-byte blocks: a 300-byte record at offset 8000 starts in block 1 at position 3904. Its first 192 bytes are there, and the remaining 108 are at the start of block 2.

The WAL does not use this wrapper. It has its own fragmentation rules, described in [04-wal.md](04-wal.md).

## Edge cases

- **Shared memory.** Store a copy in the cache and return a copy, or document the result as read-only. The WAL clears and reuses its block buffer, so a cache that kept the same slice would silently lose its content.
- **Reading past the end of the file** must return a distinct end-of-file error, because the WAL and SSTable readers use it to stop.
- **Deleted files.** When a WAL segment or an SSTable is deleted, drop its blocks from the cache and close any open handle to it. Windows refuses to delete an open file.
- **Merkle validation** needs a way to read from disk without the cache. Otherwise, a file changed on disk while the program runs can still look correct. Provide this as an option of the Block manager. See [08-merkle-tree.md](08-merkle-tree.md).
- **Sync.** The WAL needs its blocks synced with `fdatasync` before it confirms a record. A new SSTable needs one sync per file before its WAL segments are deleted. A separate sync operation supports both without syncing every block. [R]

## Done when

- [ ] The second read of the same block does not touch the disk
- [ ] A write updates a cached block, and does not add one that was not cached
- [ ] The least recently used block is the one evicted, and a read counts as a use
- [ ] A block of the wrong size is rejected
- [ ] All tests pass with 4, 8 and 16 KB blocks
- [ ] A search of the code finds no file reads or writes outside this package, apart from the config
