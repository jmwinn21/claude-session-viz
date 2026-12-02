# Vault indexing in csviz

For an agent comparing csviz's vault indexing with another indexer, so the better design wins.
It covers what csviz needs from an index, how it builds one today, what that costs, where it is
weak, and how to test a replacement against it. File references are relative to the repo root.

## 1. What csviz needs from an index (the contract)

Any replacement must provide these for every Markdown note in each linked vault. Everything else in
csviz (TUI, desktop app, browser view, Herdr mod) reads only these.

| Field | Meaning | Used by |
|---|---|---|
| absolute path | file on disk | `vault.ByPath`: "touched" links from tool-call paths |
| `Rel` | path inside the vault, `/`-separated | `obsidian://` open links, display |
| `Title` | file name without `.md` | topic matching (score 3), `Resolve` |
| `Folder` | first path segment | topics (`Folder/`) |
| `Aliases` | frontmatter `aliases` | topic matching (score 3) |
| `Tags` | frontmatter `tags` plus inline `#tags`, sorted, deduplicated | topic matching (score 1 each), topics (`#tag`) |
| `Links` | `[[wikilink]]` targets (before `|`, `#`, `^`) | graph edges between notes, through `Resolve` |

Lookups the index must answer:

- `ByPath(abs) -> note`: exact match on a cleaned absolute path.
- `Resolve(name) -> note`: file-name match, case-insensitive; on duplicate names the shortest
  `Rel` wins (Obsidian's rule).
- Topic-match candidates for a piece of text (section 3).

Walk rules: skip hidden folders (`.git`, `.obsidian`, ...) and `node_modules`; read `*.md` only;
skip unreadable files and keep going.

## 2. How it is built today

`internal/vault/vault.go`, `vault.Load(root, prev)`:

1. `filepath.WalkDir` collects every `.md` file with its size and mtime.
2. A file whose size and mtime match `prev` reuses the parsed note from the previous load.
3. The rest are read and parsed on all CPUs (one worker per core).
4. Parsing (`parseNote`) reads frontmatter `aliases` and `tags` with a small hand-written list
   reader (not a YAML parser), then runs two regexes over the body: inline tags and wikilinks.

`internal/model/model.go`, `Refresh`: the model keeps the last `*Vault` per vault path in memory
and passes it as `prev`, so an "Import new sessions" re-reads only changed notes. A new process has
no `prev` in memory, so it reads one from the archive's `notes` table (`internal/store/notes.go`,
`Store.Vault`), and after each load `Store.SaveVault` writes only the notes that were parsed
again and deletes the ones that are gone. Rows carry `vault.Version`; bump it when `parseNote`
extracts something new, so stored notes are parsed again.

## 3. Topic matching

`internal/link/link.go`. A session links to notes in two ways:

- **Touched:** a note's absolute path appears in a tool call: a `file_path`, `path` or
  `notebook_path` argument, or an absolute or `~/` path inside a Bash command. Uses `ByPath`.
- **Topic match ("related"):** the note's title, an alias or a tag appears in the session's text.

Topic matching, exactly:

1. Session text = title + the first 20 prompts.
2. `normalize`: lower-case, every run of non-letters/digits becomes one space, trim.
3. The session's phrases = every run of 1 to 6 consecutive words (`maxWords = 6`). Titles longer
   than 6 words never match.
4. Note phrases are normalized the same way. Phrases shorter than 2 characters, made only of
   digits, or on the stop list (`readme`, `index`, `todo`, `notes`, `inbox`, `untitled`, `test`,
   `the`, `and`, `claude`, `agents`) are never indexed.
5. Score per note: title +3, any alias +3 (once), each tag +1. Keep notes scoring 3 or more,
   leave out notes already "touched", keep the top 5 per session. Ties keep vault order, then
   walk order.

Implementation: `link.NewIndex` builds, once per load, a map from each normalized title, alias and
tag to the notes carrying it. Matching a session is one map lookup per session phrase, so the cost
depends on the session's text length, not on the number of notes. Before this, every session
checked every note, which grew as sessions × notes.

## 4. Measured cost

On a laptop with 8 cores, 75 sessions and 4,266 notes:

| Stage | Before | After |
|---|---|---|
| Whole load (`took` in `/api/stats`) | 1.1-1.3 s | 0.35 s |
| Vault walk + parse (first load in a process) | 590 ms | parallel; not measured separately |
| Topic matching, all sessions | 350 ms | negligible |

Sessions × notes was the term that grows; with thousands of sessions it reached seconds. After the
change, a first load is dominated by the vault parse and by importing changed transcripts.

## 5. Known weaknesses (where another indexer can win)

1. ~~**No persistence.**~~ Fixed: parsed notes are stored in the archive (section 2). On a
   21,213-note vault with 227 sessions, `took` went from about 750 ms to about 555 ms for every
   new process (the Herdr mod's case). The first run after upgrading writes every note and takes
   about 1.06 s. The archive grows by about 10 MB for that vault. The walk and `stat` of every
   file remain (about 130 ms).
2. ~~**Links are recomputed for every session on every load.**~~ Fixed: links are cached per
   session in the archive's `links` table (`internal/model/linkcache.go`), keyed by the session's
   end time and counts, a hash of every note's path, size and mtime, and `link.Version`. Any note
   change makes every session's links again, since topic matching weighs all notes. With 76
   sessions, a warm load went from about 625 ms to about 250 ms, and
   the index is not built at all when every session hits the cache.
3. **Title, alias and tag matching only.** Note bodies are never searched. Tried and rejected:
   an FTS5 index over title, aliases, tags and body (porter stemming, bm25 with column weights
   10/10/3/1), queried with each session's words joined by OR. On the 21,213-note vault it built
   in about 2 s but took 60 s to match 227 sessions (today's matcher takes milliseconds), and
   every session got five hits, led by hub notes that share words with everything. Body search
   needs a relevance floor and a much shorter query (a few distinctive terms, not every word)
   before it is worth another try.
4. **Hand-written frontmatter reader.** It handles the list shapes Obsidian writes, not all YAML.
5. **Hand-tuned stop list.** It is fixed in code; an indexer with term statistics (IDF) could down-weight
   common words automatically.
6. **Change detection by size + mtime.** Fast, but a sync tool that preserves mtime on changed
   content would be missed. A content hash fixes that at some read cost.

## 6. Plugging in another index

csviz needs the contract in section 1 for each vault. Options, least change first:

- **Adapter:** make `vault.Load` read notes from the other index (its database or export) instead
  of walking files. Keep the `Vault` type and its lookups; nothing else changes.
- **Persisted csviz index:** done (section 2).
- **Search-backed matching:** keep the vault walk for touched links and `Resolve`, but replace
  `Index.Related` with a query to a full-text index using the session text.

csviz runs on Linux, macOS, Windows and WSL as a single Go binary without cgo. A replacement must
keep that, or stay optional with today's walk as the fallback.

## 7. How to compare fairly

1. **Speed:** `csviz json /api/stats` prints `took` in nanoseconds: the full load including
   transcript import and vault indexing. Run it twice and use the second run, after the import
   has caught up. The desktop app shows the same figure as "loaded in … ms".
2. **Same answers:** links must not change by accident. Save the graph before and after:
   `csviz json /api/graph > before.json`, switch builds, run it again, and compare the two element
   sets ignoring order. Every node and edge, touched and related, should match. Any difference
   should be explained and intended.
3. **Tests:** `make test`. `internal/link/link_test.go` and `internal/vault/vault_test.go` cover the
   rules above on a small made-up vault (`internal/link/testdata/vault`).

Report: the timings for both, the graph difference (ideally none), and which weaknesses in
section 5 the other approach removes.
