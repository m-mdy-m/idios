# Mimi project map

The project map is what IDIOS can tell about a folder without a model. **Learn** builds it first, and you can build it alone.

```sh
idios mimi map ~/code/project                       # build or refresh, then print
idios mimi map --section operational ~/code/project # one dimension
idios mimi map --rebuild ~/code/project             # analyze every file again
idios mimi status ~/code/project                    # current, stale or unknown
```

In the chat, connect a folder and open **Project map**.

## What it contains

- **Seven dimensions:** structural, technical, architectural, convention, operational, historical and task.
- **Evidence:** each fact records its source files, their SHA-256 hashes and how it was derived. The map records when it was extracted.
- **Kind:** `observed` was read from a file, `inferred` was concluded from what was read (module dependencies), `unknown` is missing.
- **Architecture:** module dependencies, entry points, API contract files and literal HTTP route declarations (Go `Handle`/`HandleFunc`, JavaScript/TypeScript Express-style methods, Python decorators). Mounted prefixes, dynamic paths and full data flow are not resolved.
- **Files to read first,** each with its reasons.
- **Symbols:** Go files are parsed. Other supported languages use line patterns, which can miss declarations; the method is shown.
- **References:** Go package-level function and type uses are indexed from the syntax tree, resolving same-package identifiers and imports within indexed modules. This is syntactic, not type-checked, and capped at 20 uses per declaration and 2,000 entries; other languages have no reference index yet.

After a folder is mapped, Mimi can query facts, symbols and Go references while answering. It reads the folder again on each query.

## Freshness

`status` reports added, modified, removed and renamed files and how many facts came from changed sources. Refresh analyzes only changed content again. **Learn** keeps the existing notes, without asking the model, while every file they came from and every listed directory is unchanged. Use `idios mimi learn --rebuild` to write them again.

A project with more than 60 files is learned one top-level folder at a time, for at most eight folders, the most important first. When the model cannot finish a folder, the note names it and the next **Learn** tries again. To get more detail about one folder, learn it by its path.

## What is left out

The map lists what it did not learn. RTF files are read as plain text; basic formatting and embedded objects are stripped, and RTF cannot be edited through Mimi actions. PDF and office documents are not extracted: convert them to text or Markdown. Binary files and files over 1 MiB are reported. Git history is not read.

Credential files, private keys, hidden directories (except a few such as `.github`), `node_modules` and `vendor` are never listed. Build outputs such as `dist` and `target` are excluded by default.

An optional `mimi.json` at the folder root changes what is indexed. It cannot expose anything listed above as never listed.

```json
{ "include": ["dist"], "exclude": ["fixtures/**", "*.snap"], "max_files": 5000 }
```

Limits: 3,000 files by default (10,000 at most), 1,000 directories, 16 levels, 500 entries per directory and 64 MiB of text. A map that hits a limit says so.

`idios mimi forget DIR` removes the folder's notes and map.
