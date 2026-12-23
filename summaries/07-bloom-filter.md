# Bloom filter (SSTable Filter)

**Spec:** 1.3.2. **Grade:** 6. **Package:** `internal/bloom`.

A small bit array that quickly says that a key is **certainly not** in an SSTable, or that it **may be**. It saves the engine from opening the Summary, Index and Data of tables that cannot contain the key.

This document covers only the filter inside an SSTable. The Bloom filter as a user data type (2.3) is a grade 10 requirement.

## Must have

- One filter per SSTable, built from **all keys** in Data. [S 1.3.2]
- `m` bits, all starting at 0, and `k` hash functions. [L1 p8]
- `m` and `k` calculated from the expected number of keys and the allowed false-positive rate, never picked at random. [L1 p16]
- Two operations: add a key, and check a key. [L1 p7]
- Saved to disk together with everything needed to use it again: `m`, `k` and the hash seeds.
- Checked **first**, before the Summary, Index and Data. [S RP, L7 p15]

## Must not

- No false negatives. If a key is in the table, the filter must say "maybe". A wrong "no" makes stored data disappear.
- No leaving out deleted keys. **Tombstones must be added too.** Otherwise, the filter says "no", the search moves to an older table, and the deleted value comes back.
- No treating "maybe" as "yes". The Index gives the real answer. [L1 p11]
- No removing of keys. A basic Bloom filter does not support it, and an SSTable never changes anyway. [L1 p7, p17]
- No hash whose result differs between runs. Go's `hash/maphash` uses a random seed for each process, so a filter loaded after a restart would give wrong answers.
- No `encoding/gob` for saving. It is common in online examples and is forbidden here. [S rules]
- No third-party Bloom filter or murmur package without approval. [T]

## Formulas

For `n` keys and false-positive rate `p`: [L1 p16]

```text
m = - n * ln(p) / (ln 2)^2        bits, rounded up
k = (m / n) * ln 2                hash functions, rounded to a whole number, at least 1
```

`n` is known exactly at flush time, because the merged Memtable content has already been counted. [L7 p15]

**Example.** For `n = 1000` and `p = 0.01`:

- `m = 9586` bits, about 1.2 KB, or 9.6 bits per key regardless of key length [L1 p7]
- `k = 7`

The rate `p` is a config value set by the team. [T] The specification does not ask for it to be configurable.

## Hash functions

The specification does not name one. The lecture lists MD5, SHA-256 and murmur as examples. [L1 p4] Go's standard library offers `hash/fnv`, `crypto/md5` and `crypto/sha256`, none of which is a serialization library.

There is no need for `k` different algorithms. Use one algorithm with `k` different seeds, by hashing the seed together with the key. [R] Save the seeds, or derive them from a fixed rule such as 0, 1, 2 and so on.

## File format

The specification does not fix the layout. A proposal to agree on: [R]

```text
filter.db
+----------+----------+-----------------+----------------------+
| m (8 B)  | k (4 B)  | k seeds (4 B)   | bits, ceil(m / 8) B  |
+----------+----------+-----------------+----------------------+
```

## Data flow: building

```text
sorted records from flush, count n
            |
            v
  calculate m and k, create m zero bits
            |
            v
  for each key (tombstones too): set bits h1(key) % m ... hk(key) % m
            |
            v
  serialize --> Block manager --> filter.db
```

1. Calculate `m` and `k` from the exact number of records and `p`.
2. For every key, calculate `k` positions and set those bits to 1. A bit that is already 1 stays 1.
3. After the last key, write the parameters and the bits through the Block manager.

## Data flow: checking

```text
GET key --> load filter.db through the Block manager
                     |
                     v
       bits h1(key) % m ... hk(key) % m
                     |
        any bit is 0?          all bits are 1?
              |                       |
        certainly not here       maybe here
              |                       |
         next SSTable          Summary, Index, Data
```

1. Load the filter. Unlike Data, Index and Summary, the specification does not require reading it block by block. The read path says the filter is loaded. It still comes through the Block manager.
2. Calculate the same `k` positions for the key.
3. Stop at the first 0 bit and answer "no". If every bit is 1, answer "maybe".

A filter may be kept in memory after the first load, since its table never changes. [R]

## Done when

- [ ] Every added key returns "maybe", with no exception
- [ ] On keys that were never added, the measured false-positive rate is close to `p`
- [ ] A filter saved, then loaded in a **new process**, gives the same answers
- [ ] A deleted key returns "maybe" in the table that holds its tombstone
- [ ] The filter works with a single key
