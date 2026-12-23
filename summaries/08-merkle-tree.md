# Merkle tree (SSTable Metadata)

**Spec:** 1.3.5. **Grade:** 7. **Package:** `internal/merkle`.

A tree of hashes over the values in Data. It lets the user check whether an SSTable was changed after it was written, and shows where.

## Must have

- A Merkle tree of **all values** in the Data structure, stored as the table's Metadata. [S 1.3.5]
- A validation operation **started by the user**, who picks the SSTable. [S 1.3.5]
- Validation reports **whether** Data was changed and **where**. [S 1.3.5]
- A binary tree, built from the leaves up to the root. [L8 p8, p9]
- A collision-resistant hash function. [L8 p8]
- When a level has an odd number of nodes, an **empty** element completes the last pair. [L8 p9, p11]

## Must not

- No CRC32 as the tree hash. It detects accidental errors, but it is not collision resistant. [L8 p8]
- No values inside the tree. Every node holds only a hash. [L8 p14]
- No storing of the root alone. A root tells you that something changed, but not where.
- No duplicating of the last node when a pair is missing. Some online versions do that; the lecture adds an empty element. [L8 p11]
- No loading of all of Data to validate it. Read it block by block. [S 1.3.1]
- No repair. Validation reports; it does not change the table. SSTables are immutable. [L7 p3]
- No use of `GET` to validate. It would read from the Memtable or the cache instead of this table's file.
- No serialization or third-party Merkle libraries. [S rules, T]

## How the tree is built

```text
                     root = H(h31 + h32)
                    /                   \
         h31 = H(h21 + h22)        h32 = H(h23 + empty)
          /            \                 /        \
  h21 = H(h1+h2)  h22 = H(h3+h4)  h23 = H(h5+empty)  empty
    /     \          /     \          /     \
   h1     h2        h3     h4        h5    empty
   |      |         |      |         |
 value1 value2   value3  value4   value5
```

- A leaf is the hash of one value: `h1 = H(value1)`.
- An inner node is the hash of its two children joined together.
- `empty` has no bytes, so `H(h5 + empty)` is the hash of `h5` alone. The lecture calls it a neutral element. [L8 p9]
- Leaves follow the order of records in Data, so leaf `i` belongs to record `i`. This is how validation finds the place of a change.
- A tombstone has an empty value and **still gets a leaf**. Skipping it would shift every later leaf.

**Hash function:** the choice is still open in the README. SHA-256 from Go's `crypto/sha256` fits the requirement and is listed in L1 p4. [R]

**What a leaf covers.** The specification says "all values". A change to a key, timestamp or tombstone byte then leaves the tree unchanged. See open decision 2 in [00-overview.md](00-overview.md).

## File format

The lecture suggests writing the tree level by level. [L8 p23] The specification does not fix the bytes. A proposal to agree on: [R]

```text
metadata.db
+-------------------+------+---------+---------+-- ... --+--------+
| leaf count (8 B)  | root | level 2 | level 3 |         | leaves |
+-------------------+------+---------+---------+-- ... --+--------+
```

The leaf count is enough to work out the size of every level: each level has half as many nodes as the one below, rounded up. Empty elements do not need to be stored.

**Example.** Five values give levels of 5, 3, 2 and 1 nodes, 11 hashes in total. With SHA-256 that is 11 * 32 = 352 bytes, plus the 8-byte count.

## Data flow: building at flush

```text
records in key order --> H(value) for each --> leaves
                                                  |
                              join pairs, hash, repeat until one node
                                                  |
                                                  v
                              level order --> Block manager --> metadata.db
```

1. While the SSTable writer writes each record to Data, it also passes the value here.
2. Hash the value and keep only the hash.
3. After the last record, build the levels up to the root.
4. Write the leaf count and all levels through the Block manager.

## Data flow: validation

```text
user picks an SSTable
        |
        +--> read metadata.db --------------> stored tree
        |
        +--> read data.db block by block
             hash every value --------------> new tree
                                                 |
                                                 v
                                          compare the roots
                                          /              \
                                      equal            different
                                        |                  |
                                  "no changes"     go down only into children
                                                   that differ, to the leaves
                                                           |
                                                   "record i was changed"
```

1. The console lists the SSTables, and the user picks one.
2. Read the stored tree.
3. Read Data from the start, record by record, and hash each value.
4. Build a new tree by the same rules.
5. Compare the roots. If they are equal, report that the table is unchanged. [L8 p21]
6. If they differ, compare the children and continue only where hashes differ, until the leaves are reached. [L8 p21]
7. Report every changed record: its position, its offset in Data and its key.

## Edge cases

- **Validation must read from the disk, not from the block cache.** If a block was cached before someone edited the file, the cached copy still looks correct and the change is missed. This is a likely test at the defense: edit `data.db` in a hex editor while the program runs, then validate. Use a Block manager read that skips the cache.
- **Changed lengths.** If a Key Size or Value Size was edited, the records after it cannot be parsed. Report the offset where reading failed, as this also answers "where".
- **A different number of records** than the stored leaf count is a change in itself. Report it.
- **Damaged Metadata.** If `metadata.db` was edited, recalculate the stored tree from its own leaves. If it does not match its stored root, report that the Metadata itself is damaged. [R]
- **Hidden records.** The token bucket record is also in Data. If it is the changed one, do not show its key to the user. [S 2.2]

## Done when

- [ ] A new table validates without changes
- [ ] One changed byte in a value is found, and the right record is reported
- [ ] Changes in two different records are both reported
- [ ] It works for 1, 2, 5 and 8 records, and for tables containing tombstones
- [ ] A file edited while the program is running is detected
- [ ] The tree loaded from disk is identical to the one that was built
