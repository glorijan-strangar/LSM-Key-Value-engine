# Rate limiter (token bucket)

**Spec:** 2.2. **Grade:** 8. **Package:** `internal/ratelimit`.

Limits how many requests the user can make in a period of time.

## Must have

- The **Token Bucket** algorithm. [S 2.2]
- Parameters set by the user: the **number of tokens** and the **reset interval**. [S 2.2]
- Its state serialized and stored **in the system, like any other record**. [S 2.2]
- The user must not see that record or perform **any operation** on it. [S 2.2]
- Every user request is checked, `GET` included. [L11 p33]
- A rejected request gets a message. [L11 p33]

The README shows the limiter only in the write path. The lecture says "for every user request", so it belongs in front of the read path too.

## Must not

- No other algorithm: leaky bucket, fixed window counter, sliding log and sliding window are only listed for comparison. [S 2.2, L11 p30]
- No separate file for the state. It goes through the WAL and the Memtable like other records. [S 2.2]
- No JSON or other serialization library for the state. [S rules]
- No `golang.org/x/time/rate` or a similar package. The algorithm is the graded part. [R]
- No limiting of internal operations. Saving the bucket, WAL replay and flush do not spend tokens. If saving the bucket needed a token, it would call itself without end.
- No background timer to refill tokens. The check happens when a request arrives. [L11 p33]

## State

Two values: the number of tokens left, and the time of the last reset. [L11 p34, p35]

A proposed layout, to agree on: [R]

```text
+-------------------+-----------------------+
| tokens left (8 B) | last reset time (8 B) |     little-endian
+-------------------+-----------------------+
```

- These 16 bytes are the **value** of a normal record stored under a reserved key.
- Use the wall clock time (Unix time). It has to make sense after a restart.
- The capacity and the interval are not part of the state. They come from the config, so a changed config applies at the next reset.

## Algorithm

From L11 p33. All tokens return at once when the interval has passed. They do not trickle back one by one.

```text
request arrives
      |
      v
has the interval passed since the last reset?
      |                         |
     yes                        no
      |                         |
tokens = capacity               |
last reset = now                |
      |                         |
      +------------+------------+
                   v
             tokens > 0 ? --no--> reject with a message
                   |
                  yes
                   v
        tokens = tokens - 1 --> save state --> run the request
```

**Example** with 3 tokens per minute: [L11 p34]

| Request at | Last reset | Tokens before | Result | Tokens after |
|---|---|---|---|---|
| 11:01:20 | 11:01:05 | 3 | accepted | 2 |
| 11:01:25 | 11:01:05 | 2 | accepted | 1 |
| 11:01:30 | 11:01:05 | 1 | accepted | 0 |
| 11:01:35 | 11:01:05 | 0 | **rejected** | 0 |
| 11:03:00 | reset to 11:03:00 | 3 | accepted | 2 |

## Data flow: a request

```text
user request --> reserved key? --yes--> refuse
                      |
                      no
                      v
                 token bucket --empty--> reject
                      |
                      ok
                      v
      internal PUT(reserved key, state) --> WAL --> Memtable
                      |
                      v
             the user's own operation
```

1. The console passes the request to the engine.
2. If the key is reserved, refuse it.
3. Run the algorithm above.
4. After taking a token, save the new state with an **internal** put. It uses the same WAL and Memtable, but skips the limiter and the reserved key check.
5. Run the user's operation.

A rejected request changes nothing, so there is nothing to save.

**Cost to be aware of.** With this flow, even a `GET` adds one WAL record. In the Memtable, the state always replaces the same entry, so it takes no extra space there. See open decision 9 in [00-overview.md](00-overview.md).

## Data flow: startup

1. After the WAL has been replayed, read the reserved key through the internal read path: Memtable, cache, SSTables.
2. If it exists, load the tokens and the last reset time. If more tokens are stored than the current capacity allows, lower them to the capacity.
3. If it does not exist, this is the first run: start with a full bucket and the current time.

Restarting the program therefore does not give the user new tokens.

## Hiding the record

The reserved key has to be blocked everywhere the user can reach:

| Place | What to do |
|---|---|
| `PUT`, `GET`, `DELETE` | Refuse a reserved key |
| Merkle validation report | Do not print the reserved key |
| Any later listing or scan | Skip reserved keys |

A reserved **prefix**, such as `__sys__`, is better than a single key, because other hidden system records can use it later. [R] The refusal message should not reveal what is stored there.

## Edge cases

- **Clock moved back.** If the current time is before the last reset, treat it as a reset. Otherwise, the user could stay blocked for a long time. [R]
- **Flush.** The state record reaches SSTables like any other. Its newest version wins by the normal read order.

## Done when

- [ ] The table above is reproduced in a test with a fake clock
- [ ] The state survives a restart, both before and after a flush
- [ ] `PUT`, `GET` and `DELETE` on the reserved key are all refused
- [ ] `GET` requests also spend tokens
- [ ] WAL replay does not spend tokens
- [ ] Changing the two parameters in the config changes the behaviour
