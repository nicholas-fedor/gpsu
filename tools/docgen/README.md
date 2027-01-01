# docgen

docgen writes gpsu's CLI reference as Hugo content into `docs/content/usage/cli-reference/`. Each command gets one page with front matter.

## How it works

docgen builds the same cobra command tree the binary runs with `cmd.DocRoot` and reads its metadata. No command is executed. The pages therefore cannot drift from the shipped commands. cobra adds its `completion` command when the binary runs. docgen adds it the same way. Flags read the environment only when a command runs. The pages therefore show the built-in defaults.

## Layout

```text
tools/docgen/
    doc.go            Package comment
    main.go           Flags, the entry point, and the command tree
    models.go         Page data for the templates
    extractor.go      Walks the command tree into page data
    markdown.go       Turns help text into Markdown
    generator.go      Writes every page and removes stale ones
    renderer.go       Renders the embedded templates
    templates/
        command.tmpl  A command's page
        index.tmpl    The index page, which is also the root command's page
```

## What is documented

Every command that `gpsu --help` lists except `help`, with their subcommands. Hidden and deprecated commands get no page.

Each page starts with front matter. The command path is the `title`. The command's own name is the `linkTitle` the site's navigation shows. Its one-line description is the `description`. The values are double-quoted. A colon or a quote in a description then cannot change the front matter. The page then shows the command's description and usage lines. It also shows its examples and subcommands. Its own flags and the global flags it inherits follow in tables. Defaults that are their type's zero value are left blank as `--help` leaves them out. Each paragraph of help text becomes one line. Tab-indented command lines become code blocks. Headings in help text become bold lines. Every page then keeps one heading outline.

## Usage

```bash
task docs
```

or directly:

```bash
go run ./tools/docgen -out ./docs/content/usage/cli-reference
```

| Flag | Default | Description |
|---|---|---|
| `-out` | `./docs/content/usage/cli-reference` | Directory to write the Hugo pages to |

A run removes the `_index.md` of every directory whose command the tree no longer has. It then removes each directory left empty. Every other file stays.

## Checks

`TestReferenceIsCurrent` generates the reference into a temporary directory. It fails when a committed page differs, is missing, or documents no command. `task test` and `task check` therefore catch a reference that `task docs` was not run for.
