# Memtable

**Spec:** 1.2, 1.2[DZ1], 1.2[DZ2]. **Grade:** 6, with DZ1 at grade 7 and DZ2 at grade 8. **Package:** `internal/memtable`.

Holds the newest records in memory. Writes go here right after the WAL, reads look here first, and when it fills up its content becomes an SSTable.

## Must have

**Base requirements (1.2)**

- An **abstract structure** that supports adding and **logically** deleting elements. In Go, that is an interface. [S 1.2]
- A **hash map** implementation. [S 1.2]
- A maximum size set by the user, as a **number of elements** or as **memory in KB**. [S 1.2]
- Filled from the WAL at startup. [S 1.2]
- Kept strictly in memory. [S WP]

**Additional requirements**

- The structure can be a **hash map, a skip list or a B-tree**, and the user chooses. [S 1.2 DZ1]
- **N instances**, with N set by the user: `N-1` read-only and `1` read-write. [S 1.2 DZ2]
- Flush happens when **all N** tables are full. [S 1.2 DZ2]

The README plans only the hash map and the skip list. See open decision 1 in [00-overview.md](00-overview.md).

## Must not

- No physical removal on `DELETE`. A delete stores a tombstone. [S 1.2]
- No writes to a read-only table. [S 1.2 DZ2, L6 p11]
- No file access. The flush hands records to the SSTable writer. [S WP]
- No write before the WAL has confirmed the record. [S WP]
- No rejecting a record that the WAL has already confirmed. If the table fills up, accept the record and rotate afterwards. [R]
- No flush when only one of several tables is full. [S 1.2 DZ2]
- No hardcoded capacity or structure type. [S 2.1, L6 p14]

## What one entry holds

Key, value, **timestamp** and **tombstone**. The SSTable record needs all four, so store the whole `Record`. Storing only the value bytes loses the timestamp and makes a deleted key impossible to tell apart from a normal one.

## Interface

| Operation | Behaviour |
|---|---|
| Put record | Insert, or replace the entry with the same key |
| Delete key | Put a record with the tombstone set and no value, even if the key is not in the table. It may exist in an SSTable |
| Get key | Returns one of **three** results: found, found but deleted, not found |
| Size | Current element count and bytes |
| Sorted iteration | All records in ascending key order, tombstones included |

The three results of `Get` matter. "Deleted" ends the search, while "not found" continues to the read cache and the SSTables.

## Implementations

| | Hash map | Skip list | B-tree |
|---|---|---|---|
| Insert and find | O(1) on average | O(log n) expected | O(log n) |
| Order | None; sort at flush | Always sorted | Always sorted |
| Course material | Base requirement | L3 p5 to p14, L6 p9 | Mentioned in L6 p8 only |

**Skip list rules.** [L3]

- Level 0 holds every element. Each higher level holds a subset.
- Search starts at the top left: go right while the next key is smaller, otherwise go down.
- The height of a new node comes from coin flips: keep adding a level while the coin shows heads. Limit the maximum height.
- After a physical removal, empty top levels are removed too. Deletes in the Memtable are logical, so this is not part of the normal flow.

**Allowed tools.** Go's built-in `map` for the hash map, and `sort` or `slices` for sorting at flush. Neither is a serialization library. Write the skip list and the B-tree yourselves, since they are the graded material. [R]

## Data flow: write

```text
record confirmed by WAL
          |
          v
   active table (read-write)
          |
     full now? --no--> done
          |
          yes
          v
   mark it read-only
          |
   are all N full? --no--> open a new active table
          |
          yes
          v
   flush all N, then start again with one empty active table
```

1. Insert the record into the active table. If the key exists, replace the entry and adjust the size by the difference.
2. Check the limit after inserting.
3. If the table is full, mark it read-only.
4. If fewer than `N` tables exist, open a new active one.
5. If all `N` are full, flush.

With `N = 1`, the only table is flushed as soon as it is full.

**Example with N = 3:**

| Moment | Table 1 | Table 2 | Table 3 |
|---|---|---|---|
| Start | read-write | | |
| Table 1 full | read-only | read-write | |
| Table 2 full | read-only | read-only | read-write |
| Table 3 full | flush | flush | flush |
| After flush | read-write, empty | | |

## Data flow: read

1. Look in the active table.
2. Then look in the read-only tables, from the **newest to the oldest**.
3. Stop at the first match. A tombstone is also a match, and the answer is then "not found".

The order matters because the same key can be in several tables, and only the newest version is valid.

## Data flow: flush

```text
N tables --> merge, newest version of each key wins --> sorted by key
                                                            |
                                                            v
                                                     SSTable writer
```

1. Take sorted records from every table. The hash map sorts here.
2. Merge them. For a repeated key, keep only the record from the newest table.
3. **Keep the tombstones.** An older SSTable may still hold that key, and without the tombstone the deleted value would come back.
4. Pass the sorted records and their exact count to the SSTable writer. The Bloom filter needs the count. [L7 p15]
5. Empty the tables only after the SSTable is safely on disk.

Merging into one SSTable is the README's current choice. See open decision 7 in [00-overview.md](00-overview.md).

## Data flow: startup

The WAL replays its records in order, and each goes through the normal write flow above, including rotation. Two differences apply: nothing is written back to the WAL, and the original timestamps are kept. If the limits were lowered since the last run, the replay itself may trigger a flush.

## Size in KB

Define one rule and use it everywhere, for example 25 bytes of header plus the key and value lengths. [R] A replaced entry must subtract the old size, or repeated updates of one key will fill the table on paper only.

## Done when

- [ ] The same test set passes for every implementation
- [ ] A deleted key gives "deleted", not "not found"
- [ ] Updating one key 1000 times leaves one element
- [ ] With `N = 3`, no flush happens until the third table is full
- [ ] A key present in several tables returns the newest value
- [ ] The flush output is sorted, has no duplicate keys and contains tombstones
- [ ] Changing the structure in the config needs no code change
