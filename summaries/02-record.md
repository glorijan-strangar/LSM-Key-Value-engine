# Record

**Spec:** 1.1, 1.3.1. **Grade:** 6. **Package:** `internal/record`.

The unit of data in the system. One `PUT` or `DELETE` creates one record, and the same record travels through the WAL, the Memtable and the SSTable.

## Must have

- A key (string) and a value (bytes). [S basic operations]
- A **tombstone** flag marking a deleted key. [L4 p15, S 1.2 logical delete]
- A **timestamp** of when the operation happened. [L4 p15]
- Key and value lengths, so the binary form can be parsed. [L4 p16]
- `Serialize` and `Deserialize` written by hand. [S rules]
- Length checks before reading, so damaged input gives an error and never a crash. [T]

## Must not

- No serialization libraries. Only `encoding/binary` for the numeric fields. [S rules]
- No text format. The file content is binary. [L4 p17, p18]
- No WAL-specific fields (CRC, fragment type, log number) inside the record. They belong to the WAL fragment. [T]

## Format

```text
+---------------+---------------+--------------+----------------+-----+-------+
| Timestamp 8 B | Tombstone 1 B | Key Size 8 B | Value Size 8 B | Key | Value |
+---------------+---------------+--------------+----------------+-----+-------+
0               8               9              17               25    25 + Key Size
```

| Field | Type | Meaning |
|---|---|---|
| Timestamp | uint64 | Unix time in microseconds |
| Tombstone | 1 byte | `0` live, `1` deleted |
| Key Size | uint64 | Key length in bytes |
| Value Size | uint64 | Value length in bytes, `0` for a tombstone |
| Key | bytes | The key string |
| Value | bytes | Raw value |

All numbers are little-endian and the header is 25 bytes. [T]

**Example.** `PUT("user1", "Novi Sad 1")` has a 5-byte key and a 10-byte value, so the record takes 25 + 5 + 10 = **40 bytes**.

**Difference from the lecture.** The sample format in L4 p16 starts with a CRC and uses a 16-byte timestamp. Your team moved the CRC to the WAL fragment. The WAL is therefore protected, but a record in SSTable Data has no checksum. See open decision 4 in [00-overview.md](00-overview.md).

## Data flow

```text
engine: key, value, flag, timestamp
        |
        v
     Record (in memory) ------------------> Memtable keeps it as a Record
        |                                          |
    Serialize                                    flush
        |                                          |
        v                                      Serialize
  bytes + canary --> WAL fragments                 |
                                                   v
                                            SSTable Data
                                                   |
                                      Deserialize on GET, on
                                      validation and on replay
```

1. The engine creates the record **once** and stamps the time once. The WAL and the Memtable get the same record, so a replay after a restart rebuilds exactly the same state.
2. `Serialize` allocates `25 + key + value` bytes, writes the header, then copies the key and the value.
3. `Deserialize` checks that at least 25 bytes exist, reads both lengths, checks that the whole record fits in the input, and then copies the key and the value out.

**Reading a record out of Data.** The length is not known in advance. Read the 25-byte header first, compute the total size, then read the rest. Both parts may continue into the next block.

## Edge cases

- **An empty value is not a delete.** `PUT(key, "")` has Value Size `0` and Tombstone `0`. Always check the tombstone byte, never the value length.
- **Damaged lengths.** A corrupted Key Size or Value Size can be enormous. Compare each one with the available bytes separately before adding them, because adding two huge `uint64` values can overflow and pass the check.
- **An all-zero header** is padding, not a record. A real record always has a non-zero timestamp.

## Done when

- [ ] Serialize then Deserialize returns the same record, for normal, empty-value and tombstone records
- [ ] Input that is too short or has oversized lengths returns an error
- [ ] The byte layout is checked field by field in a test
