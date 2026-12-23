# External configuration

**Spec:** 2.1. **Grade:** 6. **Package:** `configs`.

Holds every setting the user can change. It is loaded once at startup, checked, and passed to the other components.

## Must have

- All user-definable settings from the specification live in an external file. [S 2.1]
- The content of the file is **checked at startup**. [S 2.1]
- Any missing setting gets a **default value defined in code**. [S 2.1]
- The program also works when the file is missing or empty. [T, L6 p18]
- An invalid value stops the program with a message that names the setting. [T]
- File format is your choice; the team uses JSON. [S 2.1, T]

## Must not

- No limits, sizes or paths hardcoded in other packages. [S 2.1, L6 p14]
- No silent correction of an invalid value. Missing means default; invalid means error. [T]
- `encoding/json` must not spread from here into data files. The library exception covers the config file only. [S rules]
- Other components must not read the file themselves. They receive values through their constructors. [R]

The config file is the one file that cannot go through the Block manager, because the block size is not known until it has been read.

## Settings

Names, types and defaults match `configs/config.go` and `configs/defaults.go`.

| JSON key | Type | Default | Valid values | Used by | Source |
|---|---|---|---|---|---|
| `block_size_kb` | uint32 | 4 | 4, 8 or 16 only | Block manager, WAL | [S 1.6] |
| `block_cache_size_kb` | uint32 | 4096 | at least one block | Block cache | [S 1.6] |
| `cache_size_kb` | uint32 | 2048 | > 0 | Read cache | [S 1.5] |
| `wal_segment_size_in_blocks` | uint16 | 64 | >= 1 | WAL | [S 1.1 DZ1] |
| `memtable_max_size_kb` | uint32 | 2048 | > 0 | Memtable | [S 1.2] |
| `memtable_instances_count` | uint8 | 2 | >= 1 | Memtable | [S 1.2 DZ2] |
| `summary_sparsity` | uint8 | 4 | >= 1 | SSTable Summary | [S 1.3 DZ1] |
| `token_bucket_capacity` | uint16 | 100 | >= 1 | Rate limiter | [S 2.2] |
| `token_bucket_refill_interval_ms` | uint16 | 1000 | >= 1 | Rate limiter | [S 2.2] |

Still missing from the code:

| Setting | Why it is needed | Source |
|---|---|---|
| Memtable structure (hash map, skip list, B-tree) | The user chooses the implementation | [S 1.2 DZ1] |
| Memtable limit by number of elements | The limit is given as a count **or** in KB | [S 1.2] |
| Bloom filter false-positive rate | Determines the filter size | [T] |
| Data directory | Avoids a hardcoded path | [T] |

Two details to watch:

- The README on `main` lists different key names, such as `block_size` in bytes. The README on `feature/memtable` matches the code. Keep one set.
- `token_bucket_refill_interval_ms` is a `uint16`, so the longest possible interval is about 65 seconds.

## Data flow

```text
defaults in code --> Config struct <-- values present in config.json
                          |
                      validation
                     /          \
                invalid          valid
                   |               |
        message + exit     passed to each component
```

1. Create a `Config` filled with the defaults.
2. Read the file. If it is missing or empty, keep the defaults and go to step 4.
3. Parse the JSON **into the same struct**. Keys present in the file overwrite the defaults; absent keys leave them alone. A syntax error or a number too large for its type is an error.
4. Validate every field against the table above. An explicit `0` in the file overwrites the default, so only validation can catch it.
5. Return the config. The engine builds the other components from it.

## Done when

- [ ] No file, an empty file and `{}` all give exactly the defaults
- [ ] A file with one key changes only that key
- [ ] `block_size_kb: 5` and `memtable_instances_count: 0` each stop the program with a clear message
- [ ] Malformed JSON is reported and never silently replaced by defaults
- [ ] Every setting the specification leaves to the user is in the file
