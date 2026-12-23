# Write-ahead log (WAL)

**Spec:** 1.1 and 1.1[DZ1]. **Grade:** 6, with DZ1 at grade 8. **Package:** `internal/wal`.

A log on disk of every `PUT` and `DELETE`. It is written before the Memtable, so the Memtable can be rebuilt after a crash.

## Must have

**Base requirements (1.1)**

- **Append-only** structure on disk. [S 1.1]
- **Segmented:** the log is split into several files. [S 1.1]
- A segment cannot be deleted until its data is permanently stored in an SSTable. [S 1.1]
- Data integrity is checked with a **CRC** on every read. [S 1.1]
- Blocks are read from disk **one at a time**. [S 1.1]

**Additional requirements (1.1[DZ1])**

- Every segment has a fixed length **given in blocks** by the user. This replaces the grade 6 rule of a fixed number of records per segment. [S 1.1 DZ1]
- User records can be **fragmented** across blocks. [S 1.1 DZ1]
- **Padding** where a block cannot be filled. [S 1.1 DZ1]
- A trailing **canary** in every record. [S 1.1 DZ1]
- Blocks reach the disk with **`fdatasync`**, or an equivalent call on systems that are not POSIX compatible. [S 1.1 DZ1]

## Must not

- No loading of a whole segment into memory. [S 1.1]
- No changing or deleting of individual records. Only whole old segments are deleted. [S 1.1, L4 p5]
- No direct file access. Blocks go through the Block manager. [S 1.6]
- No confirming a write before its bytes are synced. [S WP, T]
- No writing to the Memtable from inside the WAL. The engine does that after the WAL confirms. [S WP]
- No plain `fsync` on Linux. It also forces out metadata that is not needed. `fdatasync` is the required call. [S 1.1 DZ1, L4 p14]
- No serialization libraries. [S rules]

`golang.org/x/sys` gives access to the system calls. It is not a serialization library, but the team still wants the assistant to confirm it. [T] Each target system needs its own sync file, otherwise the project does not compile there.

## Format

### Files

Segments live in one directory with increasing numbers: `data/wal/wal_000001.log`, `wal_000002.log`, and so on. [T, L5 p6] The number gives the order. The WAL only needs the directory path and finds the segments by scanning it. [L5 p5]

### Segment, block, fragment

```text
segment = fixed number of blocks
+-----------+-----------+-----------+-- ... --+
|  block 0  |  block 1  |  block 2  |         |
+-----------+-----------+-----------+-- ... --+

block = fragments, then padding if the rest cannot be used
+------------+------------------+-----------+---------+
| FULL (r1)  |    FULL (r2)     | FIRST (r3)| padding |
+------------+------------------+-----------+---------+
```

### Fragment

```text
+---------+----------+----------+----------------+---------+
| CRC 4 B | Size 2 B | Type 1 B | Log number 8 B | Payload |
+---------+----------+----------+----------------+---------+
0         4          6          7                15
```

| Field | Meaning |
|---|---|
| CRC | CRC32 (IEEE) over everything after it, from Size to the end of the payload |
| Size | Payload length of this fragment |
| Type | `1` FULL, `2` FIRST, `3` MIDDLE, `4` LAST. `0` is never written, so it means padding or unused space |
| Log number | Sequence number of the logical record. All fragments of one record share it |
| Payload | The serialized record followed by the canary, or a part of that |

The layout follows L4 p17 and L5 p13. The team widened the log number to 8 bytes and uses it per record. [T]

The **canary** is `0xDEADBEEF`, stored as `EF BE AD DE` at the end of the whole record, not of each fragment. [T] It proves that the write was finished. The lecture version is 8 bytes long; see open decision 5 in [00-overview.md](00-overview.md).

## Data flow: append

```text
Record --> serialize --> + canary --> payload
                                        |
        +-------------------------------+
        v
  free space in block <= 15 B ? --yes--> pad with zeros, write block, next block
        |
        no
        v
  payload fits? --yes--> FULL  (or LAST if already split)
        |
        no --> FIRST (or MIDDLE), then continue with the rest
        v
  write block --> fdatasync --> confirm to engine
```

1. Receive the record from the engine. Serialize it and append the canary.
2. Check the free space in the current block. A header alone takes 15 bytes, so with 15 or fewer bytes left, pad with zeros and move to the next block.
3. If the rest of the payload fits, write it as `FULL`, or as `LAST` if earlier fragments exist. Otherwise, fill the block with a `FIRST` or `MIDDLE` fragment and repeat from step 2.
4. If the segment has used all its blocks, open the next segment.
5. Write the current block through the Block manager, even when it is only partly full, and call `fdatasync`.
6. Increase the log number and return success. Only now may the engine touch the Memtable.

In step 5 the last block is written again as more records arrive. Bytes already in it do not change, so the log is still append-only.

**Example, small record.** The 40-byte record from [02-record.md](02-record.md) plus a 4-byte canary gives a 44-byte payload. With the header, the `FULL` fragment takes 59 bytes.

**Example, fragmented record.** Blocks are 4096 bytes, 100 bytes are free, and the payload is 5000 bytes:

| Block | Type | Payload | Total with header | Payload left |
|---|---|---|---|---|
| current | FIRST | 85 | 100 | 4915 |
| next | MIDDLE | 4081 | 4096 | 834 |
| next | LAST | 834 | 849 | 0 |

## Data flow: recovery at startup

```text
scan wal/ --> sort by number --> for each segment, for each block
                                          |
                                   read fragment, check CRC
                                          |
                          FULL, or FIRST + MIDDLE... + LAST
                                          |
                                     check canary
                                          |
                              Deserialize --> Memtable
```

1. List the WAL directory and sort segments by number.
2. Read one block at a time through the Block manager.
3. Read fragments from the block. Move to the next block when 15 or fewer bytes remain, or when Type is `0`.
4. Recompute the CRC of each fragment and compare it.
5. Join fragments that share a log number. Drop an unfinished record if a new `FULL` or `FIRST` appears before its `LAST`.
6. Check the canary on the joined payload and remove it. If it is missing or wrong, the record is incomplete and is ignored. [L4 p20]
7. Deserialize the record and hand it to the Memtable in log order. Do not append it to the WAL again.
8. Continue numbering from the highest log number, and continue writing in the last segment, from the next free block. Starting a new block keeps new records apart from anything damaged at the end of the old one. [R]

**Damaged data.** When a CRC does not match, the Size field cannot be trusted either, so the start of the next fragment is unknown. Skip the rest of that block and drop the record being joined. [R] What happens next depends on the place:

- **At the very end of the log**, this is normal after a crash. The record was never confirmed, so drop it and start normally.
- **In the middle of the log**, it means real corruption. Report the segment and block to the user and do not hide it.

## Data flow: deleting old segments

This is the low-water mark strategy. [L5 p16]

1. After a flush, the engine reports the highest log number that is now safely in an SSTable.
2. A segment can go when **every** record that has a fragment in it is at or below that number.
3. The segment currently being written is never deleted.
4. Delete from the oldest to the newest. If a crash interrupts this, what remains is still the newest part of the log, so replay gives correct values.

Replaying a record that is already in an SSTable is harmless, because applying the same operation again gives the same state. [L4 p23]

## Done when

- [ ] After a kill during operation, a restart returns every confirmed record
- [ ] Records smaller than a block, exactly filling a block, and larger than several blocks all survive a restart
- [ ] A record split across two segments is read correctly
- [ ] One changed byte in a segment is detected by the CRC
- [ ] A cut-off final record is ignored and the rest is recovered
- [ ] Every segment has the configured number of blocks
- [ ] No segment disappears before its data is in an SSTable
