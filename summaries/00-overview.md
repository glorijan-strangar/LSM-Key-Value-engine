# Component specifications: overview

One document per component of the key-value engine. Each one says what the component must have, what it must not do or use, and how data moves through it.

Scope is **grade 8**, the target set in the repo's `CLAUDE.md`. Sections for grades 9 and 10 (1.4, 1.7, 2.3 to 2.9, 1.3[DZ2], 1.3[DZ3], 1.4[DZ1], 1.4[DZ2]) are not covered here.

## Documents

| File | Component | Spec section | Needed from grade |
|---|---|---|---|
| [01-config.md](01-config.md) | External configuration | 2.1 | 6 |
| [02-record.md](02-record.md) | Record format shared by WAL, Memtable and SSTable | 1.1, 1.3.1 | 6 |
| [03-block-manager.md](03-block-manager.md) | Block manager and block cache | 1.6 | 6 |
| [04-wal.md](04-wal.md) | Write-ahead log | 1.1, 1.1[DZ1] | 6, DZ1 at 8 |
| [05-memtable.md](05-memtable.md) | Memtable | 1.2, 1.2[DZ1], 1.2[DZ2] | 6, DZ1 at 7, DZ2 at 8 |
| [06-sstable.md](06-sstable.md) | SSTable: Data, Index, Summary | 1.3.1, 1.3.3, 1.3.4, 1.3[DZ1] | 6, DZ1 at 7 |
| [07-bloom-filter.md](07-bloom-filter.md) | SSTable Filter | 1.3.2 | 6 |
| [08-merkle-tree.md](08-merkle-tree.md) | SSTable Metadata and validation | 1.3.5 | 7 |
| [09-read-cache.md](09-read-cache.md) | LRU read cache | 1.5 | 7 |
| [10-rate-limiter.md](10-rate-limiter.md) | Token bucket | 2.2 | 8 |
| [11-engine.md](11-engine.md) | Engine and console: write path, read path, flush, startup | Basic operations | 6 |

## Where each rule comes from

Every rule carries a tag, so you can tell a graded requirement from a suggestion.

| Tag | Source | Weight |
|---|---|---|
| **[S 1.1]** | Specification, section 1.1. `[S WP]` and `[S RP]` are its write path and read path; `[S rules]` is "Pravila polaganja" | Mandatory |
| **[L4 p14]** | Lecture file `4.pdf`, PDF page 14 | How the course expects it to be done |
| **[T]** | Your team's `README.md` or `CLAUDE.md` | Agreed by the team |
| **[R]** | Recommendation made while writing these documents | Optional; discuss before adopting |

When two sources disagree, the specification wins. Known disagreements are listed under [Open decisions](#open-decisions).

## Rules that apply to every component

**Must**

1. All reads and writes of file content go through the Block manager. [S 1.6]
2. Binary formats are built and parsed by hand, using only `encoding/binary` or an equivalent that converts numbers to bytes. [S rules]
3. WAL, Data, Index and Summary are read one block at a time. [S 1.1, 1.3]
4. Every value the user can set comes from the config file, with a default in code. [S 2.1]
5. Files on disk are never edited in place. A change or a delete is a new record. [L4 p5, L7 p3]

**Must not**

1. No serialization libraries for data: `encoding/gob`, `encoding/json`, `encoding/xml`, protobuf, msgpack and similar. JSON or YAML is allowed for the config file only. [S rules]
2. No direct file access to WAL or SSTable content: `os.ReadFile`, `os.WriteFile`, `bufio` over a file, `io.Copy`, or `File.Read`/`File.Write` outside the Block manager. [S 1.6]
3. No `mmap` of WAL or SSTable files. It bypasses the Block manager, and the lectures present the buffer pool as the approach that keeps control in the system. [S 1.6, L4 p28]
4. No hardcoded limits, sizes or paths. [S 2.1, L6 p14]
5. No new third-party import without checking it with the team first. [T]

Concurrency is not required: the lectures state that your system will not support it [L5 p24]. The team convention still asks for mutexes around shared components. [T]

## The whole system in one picture

```text
                      user (console)
                           |
                     [ Rate limiter ]  10
                           |
          +----------------+-----------------+
          | PUT / DELETE                     | GET
          v                                  v
   +-------------+                    +-------------+  hit
   |     WAL     | 04                 |  Memtables  |------> answer
   +-------------+                    +-------------+
          | confirmed                        | miss
          v                                  v
   +-------------+                    +-------------+  hit
   |  Memtables  | 05                 | Read cache  | 09 --> answer
   +-------------+                    +-------------+
          | all N full                       | miss
          v                                  v
   +-------------+              SSTables, newest to oldest
   |    Flush    | 11           Filter 07 -> Summary -> Index -> Data 06
   +-------------+                           |
          |                                  +--> fill read cache --> answer
          v
   new SSTable 06 07 08
   then old WAL segments are deleted

   ----------------------------------------------------------------
   Every file access above goes through the Block manager and its
   block cache (03). Every setting comes from the config (01).
```

## The life of one record

1. The console turns the user's text into a key (string) and a value (bytes).
2. The rate limiter takes one token, or rejects the request.
3. The engine builds a `Record` with the current timestamp and the tombstone flag.
4. The WAL serializes the record, adds a canary, splits it into fragments if needed, writes the blocks and syncs them.
5. The same record goes into the active Memtable, and the stale entry leaves the read cache.
6. When all `N` Memtables are full, their records are merged, sorted by key and written as a new SSTable.
7. Once that SSTable is safely on disk, the WAL segments it covers are deleted.
8. A later `GET` finds the record in the Memtable, the read cache or an SSTable, in that order.

## Open decisions

These are points where the sources are silent, ambiguous or in conflict. Settle them as a team, and ask the assistant about the ones marked **Ask**.

| # | Question | Why it matters | Suggested answer |
|---|---|---|---|
| 1 | **Ask.** Must all three Memtable structures exist, or are two enough? | 1.2[DZ1] names hash map, skip list **and** B-tree and says the user chooses. The README plans only the first two | Read literally, all three are needed |
| 2 | **Ask.** Is a Merkle leaf the hash of the value, or of the whole record? | 1.3.5 says "all values", but also that changes in the Data structure must be detected. Hashing only values misses a changed key or tombstone | Values, as written, unless the assistant accepts whole records |
| 3 | **Ask.** Does the Summary have to be read block by block? | 1.3.4 says yes. L7 p9 says it should fit in memory, and the spec's own read path diagram draws it in memory | Follow the spec text: block by block |
| 4 | Should SSTable Data records carry a CRC? | The team's record has none, and the spec allows omitting fields. L7 p6 and L11 p27 expect SSTable data to be CRC protected | Add a CRC to each Data record |
| 5 | Canary size and value | Team: 4 bytes, `0xDEADBEEF`. L4 p20: 8 bytes, `0xDEADBEEFFEEDFACE`. The spec only requires a canary | Either works; be ready to explain it |
| 6 | May a fragmented record cross a WAL segment boundary? | If not, a record larger than a segment cannot be stored | Yes |
| 7 | When all `N` Memtables are full, one SSTable or several? | Affects the merge step and WAL cleanup | One merged SSTable, the README's current choice |
| 8 | Is the WAL synced after every record or after every full block? | Decides what "WAL confirms" means | After every record, as the README says |
| 9 | Is the token bucket saved after every request? | Saving each time adds a WAL record to every operation, `GET` included | Yes; it is the literal reading of 2.2 |
| 10 | Is a sequence ID needed in the record? | L7 p40 calls it important for the project. The team orders versions by timestamp and table age | Not needed for grade 8; revisit if you add compaction |
| 11 | What happens if `block_size_kb` changes while old data exists? | WAL fragments are laid out for the old block size and become unreadable | Store the block size in the data directory and refuse to start on a mismatch |
