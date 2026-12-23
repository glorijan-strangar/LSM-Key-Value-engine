# SSTable: Data, Index, Summary

**Spec:** 1.3, 1.3.1, 1.3.3, 1.3.4, 1.3[DZ1]. **Grade:** 6, with DZ1 at grade 7. **Package:** `internal/sstable`.

A sorted, unchangeable set of records on disk, created by a Memtable flush. This document covers the table as a whole and its Data, Index and Summary parts. The Filter is in [07-bloom-filter.md](07-bloom-filter.md) and the Metadata in [08-merkle-tree.md](08-merkle-tree.md).

## The five parts

| Part | Content | Needed from grade |
|---|---|---|
| Data | The records, sorted by key | 6 |
| Filter | Bloom filter of all keys in Data | 6 |
| Index | Key and Data offset for **every** record | 6 |
| Summary | Key range of the Index, plus every k-th Index entry | 6, configurable k at 7 |
| Metadata | Merkle tree of all values in Data | 7 |

## Must have

- All five parts are created when the table is created. [S 1.3, L7 p2]
- Records in Data are sorted by key in ascending order. [S WP, L7 p3]
- Data uses the WAL record structure, or that structure with some fields left out. [S 1.3.1]
- Every Index entry has a key from Data and its **offset**. [S 1.3.3]
- The Summary holds keys and offsets into the Index, plus the **minimum and maximum key**. [S 1.3.4]
- The Summary density is chosen by the user. Degree 5 means every 5th Index entry goes into the Summary. [S 1.3 DZ1]
- Data, Index and Summary are read **block by block**. [S 1.3.1, 1.3.3, 1.3.4]

## Must not

- No changes after creation: no edits, no in-place deletes, no appends. [L6 p20, L7 p3]
- No loading of all of Data, Index or Summary into memory. [S 1.3]
- No scanning of Data to find a key. The path is always Filter, Summary, Index, Data. [S RP]
- No dropping of tombstones during a flush. An older table may still hold the key. [L7 p17]
- No direct file access. [S 1.6]
- No serialization libraries. [S rules]
- No varint, delta encoding, compression or data block hash index. They belong to 1.3[DZ2] and 1.3[DZ3], which are grade 9. [S grading]

## Files

```text
data/sstable/sst_L0_000001/
    data.db   index.db   summary.db   filter.db   metadata.db
```

The number grows with every flush, so a higher number means a newer table. [T] L7 p40 mentions at least two ways to store the parts; your team chose separate files.

## Formats

**Data** is the record from [02-record.md](02-record.md), one after another. A record may cross a block boundary, using the byte stream from [03-block-manager.md](03-block-manager.md).

The exact Index and Summary bytes are not fixed by the specification or the README. This is a proposal to agree on. [R]

```text
Index entry
+--------------+-----+------------------+
| Key Size 8 B | Key | Data offset 8 B  |
+--------------+-----+------------------+

Summary
+------------------+-------------------+-------------------+---------+---------+-- ...
| Index length 8 B | Entry count 8 B   | min key | max key | entry 0 | entry 1 |
+------------------+-------------------+-------------------+---------+---------+-- ...

Summary entry
+--------------+-----+------------------+
| Key Size 8 B | Key | Index offset 8 B |
+--------------+-----+------------------+
```

- The minimum and maximum key are each stored as a size followed by the bytes.
- Offsets are byte offsets from the start of the file, not block numbers.
- The two numbers at the start are needed because files are padded to whole blocks. Without them, a reader cannot tell the last entry from the padding.
- L7 p8 also suggests storing the record size in the Index. It is optional, since the record header already holds the lengths.

## Data flow: creating a table

```text
sorted records + exact count (from flush)
        |
        +--> Data -----------> offset of each record
        |                          |
        |                          v
        +--> Bloom filter       Index --------> offset of each entry
        |                                          |
        +--> hash of each value                    v
                 |                        Summary (every k-th entry,
                 v                          min key, max key)
            Merkle tree
```

1. Create a temporary directory for the new table.
2. For each record in key order:
   - note the current Data offset, then write the record to Data
   - note the current Index offset, then write the key and the Data offset to the Index
   - if this is entry 0, k, 2k and so on, add the key and the **Index** offset to the Summary
   - add the key to the Bloom filter
   - hash the value for the Merkle tree
3. The first key is the minimum and the last key is the maximum. Write the Summary.
4. Write the Filter and the Metadata.
5. Pad the last block of each file and sync all files.
6. Rename the directory to its final name. From now on the table is visible to reads.
7. Tell the engine that the flush succeeded. Only then may WAL segments be deleted. [S 1.1]

The temporary name protects against a crash in the middle: at startup, temporary directories are deleted, and the WAL still has all of their data. [R]

## Data flow: finding a key

```text
key
 |
 v
Filter: maybe present? ------no-----> next table
 |
 v
Summary: min <= key <= max? --no----> next table
 |
 v
Summary: last entry with key <= target ---> Index offset
 |
 v
Index: read from there, at most k entries
 |        \
 |         key passed without a match --> next table (filter false positive)
 v
Data offset --> read record --> live value, or tombstone
```

1. **Filter.** "No" is certain, so skip this table. "Maybe" continues.
2. **Summary range.** If the key is outside the minimum and maximum, skip this table.
3. **Summary entries.** Read them block by block and remember the last one whose key is not greater than the target. Stop at the first greater key.
4. **Index.** Start at that offset and read entries one at a time. A match gives the Data offset. A greater key means that the target is not here. At most `k` entries are read.
5. **Data.** Read the record at the offset. Check that its key equals the target.
6. Return the record. A tombstone is a final answer: **stop**, and do not look in older tables.

**Example.** Ten records have keys `k00` to `k09` and 10-byte values, and the sparsity is 5. A Data record takes 25 + 3 + 10 = 38 bytes, and an Index entry takes 8 + 3 + 8 = 19 bytes.

| Summary | Key | Index offset |
|---|---|---|
| min, max | `k00`, `k09` | |
| entry 0 | `k00` | 0 |
| entry 1 | `k05` | 95 |

`GET(k07)`: it is within the range, the last sampled key not greater than it is `k05`, so reading starts at Index offset 95. The entries `k05`, `k06`, `k07` are read. The third one gives Data offset 7 * 38 = 266, and the record is read from there.

## Order of tables

Without an LSM tree, every table is on level 0, where key ranges overlap. [L9 p8] Check the tables from the **newest to the oldest** and stop at the first record found.

## Sparsity trade-off

| Smaller k | Larger k |
|---|---|
| Bigger Summary, more Summary blocks to read | Smaller Summary |
| Fewer Index entries to scan | More Index entries to scan |

The sparsity in effect does not have to be stored in the table. A lookup only reads until it passes the target key, so changing the config does not break old tables.

## Edge cases

- **One record in the table:** minimum equals maximum, and the Summary has one entry.
- **Records larger than a block:** the byte stream reader continues through as many blocks as needed.
- **Key order:** compare raw bytes everywhere (Go's `<` on strings does this). The Memtable, Index and Summary must all use the same order.
- **Data has no checksum** in the current record format. See open decision 4 in [00-overview.md](00-overview.md).

## Done when

- [ ] Every key written by a flush can be found, including the first and the last
- [ ] A missing key inside the range and one outside it both give "not found"
- [ ] A deleted key stays deleted even when an older table has a value for it
- [ ] The same lookups pass with sparsity 1, 5 and a number larger than the table
- [ ] Lookups pass when records and Index entries cross block boundaries
- [ ] A crash during a flush leaves no half-made table in use, and no data is lost
