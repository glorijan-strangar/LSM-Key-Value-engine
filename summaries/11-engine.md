# Engine and console

**Spec:** Basic operations, write path, read path. **Grade:** 6, extended at 7 and 8. **Packages:** `internal/engine`, `internal/cli`, `cmd/kvengine`.

The engine connects all components and decides the order in which they are called. The console is a thin layer that talks to the user.

## Must have

- A **console application** the user can interact with. [S]
- `PUT(key, value)`: the key is a string and the value is bytes. The user may type a string, which the system converts. [S basic operations]
- `GET(key)` returns the value. [S basic operations]
- `DELETE(key)` removes the record logically. [S basic operations]
- The write path and the read path exactly in the order below. [S WP, S RP]
- SSTable validation started by the user. [S 1.3.5]
- Recovery at startup. [S 1.2]

## Must not

- No Memtable write before the WAL confirms. [S WP]
- No deleting of WAL segments before the SSTable is safely on disk. [S 1.1]
- No other search order than Memtable, cache, SSTables. [S RP]
- No continuing to older tables after a tombstone.
- No storage logic in the console, and no console printing in the engine. The engine must be testable without the console. [T]
- No compaction. After a flush, the write path in the specification checks for compaction, but that is part of 1.4 (grade 9). [S grading]

## Data flow: PUT

```text
PUT(key, value)
   |
   v
1 check the key --> 2 rate limiter --> 3 build Record
                                             |
                                             v
                          4 WAL: fragments, block write, fdatasync
                                             |
                                         confirmed
                                             v
                          5 active Memtable --> 6 drop key from read cache
                                             |
                                       all N full?
                                        /        \
                                      no          yes
                                      |            |
                                     done       7 flush
```

1. Refuse an empty or a reserved key.
2. Take a token. If there are none, reject the request.
3. Build the record with the current time and tombstone `0`.
4. Append it to the WAL. If this fails, stop and report the error. Nothing else has changed.
5. Put it in the active Memtable.
6. Update or remove the key in the read cache.
7. If all `N` Memtables are full, flush.

## Data flow: DELETE

Same as `PUT`, with two differences: the record has tombstone `1` and no value, and the engine **does not check whether the key exists**. The key may be in an SSTable, so the tombstone is always written.

## Data flow: GET

```text
GET(key)
   |
   v
check the key --> rate limiter
                       |
                       v
             Memtables, newest first ---found---> answer
                       |
                       v
                  read cache ----------hit------> answer
                       |
                       v
        SSTables, newest first, for each:
          Filter --> Summary --> Index --> Data --found--> read cache --> answer
                       |
                  none has it
                       v
                  "not found"
```

1. Check the key and take a token, as in `PUT`.
2. Search the Memtables, from the active one to the oldest read-only one.
3. Search the read cache.
4. Search the SSTables from the newest to the oldest, as described in [06-sstable.md](06-sstable.md).
5. Put a live record found on disk into the read cache, then return it.

**A tombstone at any step ends the search** with "not found". The user should not be able to tell a deleted key from one that never existed.

## Data flow: flush

```text
all N Memtables full
        |
        v
merge, newest version wins, tombstones kept, sorted by key
        |
        v
write SSTable: Data, Index, Summary, Filter, Metadata --> sync --> final name
        |
        v
add it to the list of tables, as the newest
        |
        v
empty the Memtables
        |
        v
delete WAL segments that are fully covered, oldest first
```

The order guarantees that every record is always in at least one safe place:

| Crash during | Why nothing is lost |
|---|---|
| Writing the SSTable | The unfinished table is ignored at startup, and the WAL has everything |
| After the final name, before WAL cleanup | Records exist in both places. Replaying them again is harmless |
| WAL cleanup | The remaining segments are the newest ones, and the SSTable has the rest |

## Data flow: startup

1. Load and check the config. An error here stops the program.
2. Create the Block manager and the block cache.
3. Create the data directories if they are missing.
4. Find the SSTables, remove unfinished ones, and sort them from newest to oldest.
5. Scan the WAL and replay its records into the Memtables. This can trigger a flush, so step 4 has to come first.
6. Load the token bucket through the internal read path.
7. Start the console.

The read cache and the block cache start empty.

## Data flow: shutdown

1. Stop accepting requests.
2. Make sure that the last WAL block has been written and synced.
3. Close the files.

A flush is not needed. The Memtables are rebuilt from the WAL at the next start. A normal exit and a crash should lead to the same state, which also makes recovery easy to test.

## Internal and user operations

The engine needs two entrances to the same paths:

| | User operation | Internal operation |
|---|---|---|
| Called by | Console | Rate limiter |
| Spends a token | yes | no |
| May use reserved keys | no | yes |
| Goes through WAL, Memtable, SSTables | yes | yes |

## Console

```text
1) PUT
2) GET
3) DELETE
4) Validate SSTable (Merkle tree)
5) Exit
```

[T]

- Convert the typed value to bytes: `[]byte(text)`.
- Read whole lines, so values can contain spaces.
- Show clear, different messages for: value found, not found, request limit reached, key not allowed, internal error.
- For validation, list the available SSTables and let the user pick one.
- Bad input must never end the program.

## Which component is called in which path

| Component | PUT, DELETE | GET | Flush | Startup | Validate |
|---|---|---|---|---|---|
| Config | | | | yes | |
| Rate limiter | yes | yes | | yes | yes |
| WAL | yes | for the token bucket record | cleanup | replay | for the token bucket record |
| Memtable | yes | yes | source | filled | |
| Read cache | drop key | yes | | empty | |
| SSTable | | yes | created | opened | yes |
| Bloom filter | | yes | created | | |
| Merkle tree | | | created | | yes |
| Block manager | yes | yes | yes | yes | yes, without the cache |

## Done when

- [ ] `PUT`, restart, `GET` returns the value, both before and after a flush
- [ ] `DELETE` hides a value that is in an older SSTable, also after a restart
- [ ] Overwriting a key returns the newest value from every location: Memtable, cache, SSTable
- [ ] Killing the program at any moment loses no confirmed operation
- [ ] After a flush, covered WAL segments are gone and the active one remains
- [ ] The whole engine can be tested without the console
