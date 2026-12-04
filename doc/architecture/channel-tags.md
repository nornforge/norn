# Architecture: device and channel tags

Status: stages 1 and 2 implemented ([#34](https://github.com/nornforge/norn/pull/34), [#35](https://github.com/nornforge/norn/pull/35)), stages 3–5 proposed · Issue: [#30](https://github.com/nornforge/norn/issues/30)

A Norn device switches up to eight relays. Without further information, `channel 3` says nothing about what is
attached to it. This document describes how the host describes the device (where it is, what it is for) and
its channels (what is attached, what it is used for), how that description is checked, and how it is meant to
be generated instead of written by hand.

The diagrams are written in Graphviz (`diagrams/*.dot`); `make diagrams` renders them to SVG.

## Decisions

| Question | Decision | Rejected alternative, and why |
|---|---|---|
| Where do the tags live? | On the host, in a file read by `norn server` | In the flash of the firmware: needs new command types in `pkg/norn`, a firmware release and a way to write them; the protocol would grow for data the device never uses |
| How are they maintained? | In the file, read at startup and again on `SIGHUP`; writing over REST is opt-in (stage 2) | Only by editing the file and restarting: too slow for lab setups that change often ([comment on #30](https://github.com/nornforge/norn/issues/30)) |
| Structure per channel | Fixed fields `label`, `device`, `purpose`, `supply`, `console` | Free key/value pairs: flexible, but nothing the client or sequences ([#31](https://github.com/nornforge/norn/issues/31)) can rely on |
| `purpose` | One of `power`, `reset`, `boot-mode` | Free text: a sequence ([#31](https://github.com/nornforge/norn/issues/31)) or a client that acts on the purpose would silently skip `purpose: rest`. Adding a value later breaks no file; removing one would. `boot-mode` rather than `boot`, since `norn boot` already means the bootloader of the Norn device itself |
| State in `/api/v2/channels` | Read from the device in the same request, under one reservation of the device | Tags only, state via `/api/v1` per channel: one request per channel, and the states could change in between |
| A broken file on `SIGHUP` | Keep the tags in use, log the error | Stop the service: a typo would take the relays offline |
| `protected` | A boolean per channel, set only in the file: the channel can be neither switched over `/api/v1` nor tagged (`403`) | Only blocking tag writes: `--allow-tag-write` already covers that per server, and the point is to keep e.g. the supply of the host from being switched off by accident |
| Writing the file | Edit the `yaml.Node` tree of the file and replace it atomically | Encoding the structs again: loses the comments, the order and the flow style of a hand-written file |
| Lost updates | One `ETag` per channel, `If-Match` required (`428` without, `412` on a mismatch) | One `ETag` for all tags: two people tagging different channels would get in each other's way |
| File edited by hand while the server runs | Refuse to write (`409`) until the server has read it again | Apply the patch to the file on disk: the hand edits would go live unseen and unchecked by the client |
| File format | YAML | JSON: standard library only, but tedious to write by hand and without comments |
| Schema | JSON Schema, also for YAML | YAML-specific schema languages (Yamale, CUE): less tooling, no editor support out of the box |
| Generating the file | `norn-client` from the running server | `norn` on the serial port: the port is held by the running service, which would have to be stopped first |
| Generating with | `yaml.Node` | `text/template`: quoting is left to the template and breaks on ordinary input (see [stage 5](#stage-5-generate-the-file-with-norn-client-config-init)) |
| Flags of `config init` | One repeatable flag per field, named like the key in the file: `--device 2="O3C .71"` | One flag per channel with all fields packed in (`--channel 2=O3C-71:power`): needs its own separators and quoting, and is hard to read |
| Interactive input | None: the file is written in an editor, which the schema helps with, or with `norn-client tag` | A question-and-answer mode (`config init --interactive`): duplicates what the editor and the flags already do, and needs its own code and tests |
| Defaults in the schema | No | JSON Schema `default` is only an annotation; names and descriptions are specific to each setup, and the channel count comes from the device |

## Overview

![Components involved in the channel tags](diagrams/overview.svg)

The firmware and the serial protocol do not change. The tags only exist between the configuration file, the
server and its clients.

The file, given with `norn server --config <file>` or `NORN_CONFIG`; all keys are optional:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/nornforge/norn/main/schema/norn-config.schema.json
location: "Lab 2.14, desk A"
description: "O3C/O3R soak setup"
channels:
  2: { label: O3C-71, device: "O3C .71", purpose: power, supply: psu-a, console: "ser2net:2000" }
  5: { label: O3C-2G, device: "O3C 2GB .69", purpose: power, supply: psu-a, console: "ser2net:2002" }
```

- `label` is a short name, unique across the channels. It must not be a number, so `2` always means channel 2.
- `device` says what is attached.
- `purpose` is `power`, `reset` or `boot-mode` (a pin that selects how the device boots, e.g. BOOT0).
- `supply` groups channels on the same power supply: a short on one channel can pull down the others.
- `console` links the channel to the serial console of the device.

The server reads the file at startup and again on `SIGHUP`. `/api/v2/channels` returns the tags together with
the state of each channel, read from the device:

```sh
$ curl -s http://127.0.0.1:8080/api/v2/channels | jq -c '.[]'
{"index":1,"on":false}
{"index":2,"on":true,"label":"O3C-71","device":"O3C .71","purpose":"power","supply":"psu-a","console":"ser2net:2000"}
...
```

If the device fails to answer for one channel, the request fails with `502 Bad Gateway`; a list with a
missing state would look like a channel that is off.

`/api/v2/info` gains `device.location` and `device.description`; without tags it is unchanged. `/api/v1` stays
as it is, since labgrid relies on it. `norn-client list` prints the channels as a table; it also covers the
missing `norn-client get`.

## Validation: who checks what

A typo such as `lables` must not silently drop a tag, and a tag for a channel the device does not have is a
mistake in the setup. The checks are split by what each layer can know:

- The **schema** knows the structure of the file. Editors use it while the file is written.
- Only the **server** knows the device: how many channels it has is answered by the device at startup.
- Some rules can be expressed in neither JSON Schema nor YAML, e.g. that two channels must not share a label,
  because JSON Schema cannot compare values across the entries of a map. They are checked in Go.

![Where the configuration file is checked](diagrams/validation.svg)

| Rule | Editor (schema) | Server |
|---|---|---|
| Valid YAML, correct indentation | ✓ | ✓ decode, with line number |
| No unknown keys | ✓ `additionalProperties: false` | ✓ decode with `KnownFields(true)`; schema from stage 4 |
| Types (`label` is a string …) | ✓ | ✓ |
| Channel index is a positive number | ✓ `propertyNames` | ✓ decode; channel 0 at the device check |
| `purpose` is `power`, `reset` or `boot-mode` | ✓ `enum` | ✓ Go; schema from stage 4 |
| No two channels with the same label | – | ✓ Go |
| A label is not a number | ✓ `not: {pattern: "^[0-9]+$"}` | ✓ Go |
| Tagged channel exists on the device | – | ✓ after `MaxChannels` |

On `SIGHUP` the server runs the same checks. If one fails, it logs the error and keeps the tags it had.

The schema rules for the channels:

```json
"channels": {
  "type": "object",
  "propertyNames": { "pattern": "^[1-9][0-9]*$" },
  "additionalProperties": { "$ref": "#/$defs/channel" }
}
```

What the server reports today:

```text
$ norn server --config norn.yaml
Error: norn.yaml: yaml: unmarshal errors:
  line 3: field lable not found in type server.ChannelTags
```

### Keeping the schema and the code in sync

The schema and the Go structs describe the same file twice. `server/schema_test.go` prevents them from drifting
apart:

- The properties of the schema must be exactly the YAML fields of `Tags` and `ChannelTags`.
- The values of `purpose` in the schema must be exactly `server.Purposes`.
- A table of cases is run through the schema and through the server. Both must agree, apart from the cases
  only one of them can decide, which are listed explicitly (channel 0, duplicate labels).
- The YAML example in the README must be valid for both.

## Stages

![Stages](diagrams/stages.svg)

### Stage 1: file, API, schema for editors

Implemented in [#34](https://github.com/nornforge/norn/pull/34):

- `server/tags.go`: loading and checking, `--config` and `NORN_CONFIG`
- reloading on `SIGHUP`; the systemd unit has `ExecReload`, so `systemctl reload norn` works
- `/api/v2/channels` with tags and state, location and description in `/api/v2/info`
- `norn-client list`
- `schema/norn-config.schema.json`, part of the release archive, plus `server/schema_test.go`

The schema library (`santhosh-tekuri/jsonschema/v6`) is only used by the tests; it is not part of the binaries.

### Stage 2: writing tags over REST

Implemented in [#35](https://github.com/nornforge/norn/pull/35). Opt-in with `norn server --allow-tag-write` or `NORN_ALLOW_TAG_WRITE=true`; without it,
`PATCH` returns `403`.

![Writing the tags of a channel](diagrams/write.svg)

- `GET /api/v2/channels/{n}` returns one channel with its state and an `ETag` over its tags.
- `PATCH /api/v2/channels/{n}` takes a JSON merge patch (RFC 7396) of `label`, `device`, `purpose`, `console`
  and `updated_by`: a string sets a field, `null` removes it. `supply`, `protected` and `updated_at` are
  refused with `400`; they belong to the file or the server.
- `If-Match` is required. Patches run one at a time, so of two clients with the same `ETag` exactly one wins.
- The server checks the result like a file it reads (`422` for a label used twice, an unknown purpose …),
  then replaces the file through a temporary file and `rename`. The new file keeps the permissions of the old.
- Before writing, the file on disk must still be the one the server uses, otherwise `409`.
- The server sets `updated_at`; `updated_by` comes from the client (`norn-client tag` sends `user@host`)
  and is not checked. A patch without `updated_by` removes the old one rather than keep a wrong author.
- `protected` channels can be neither tagged nor switched over `/api/v1` (`403`); reading them works.
- A file with several YAML documents (`---`) is refused: only the first would be written back.

`norn-client tag <n> --label … --device … --purpose … --console …` reads the `ETag` and sends the patch; an
empty value removes a tag, `--clear` removes all four. `norn-client list` shows protected channels.

The `yaml.Node` tree keeps comments, the order of the keys and the flow style of a channel; the encoder
normalizes the spacing inside `{ }` and may change the quotes of the values it writes:

```yaml
# before
  2: { label: O3C-71, device: "O3C .71", purpose: power } # bench 1
# after norn-client tag 2 --console ser2net:2000
  2: {label: O3C-71, device: "O3C .71", purpose: power, console: 'ser2net:2000', updated_at: "2026-12-04T16:30:00Z", updated_by: ch@lab} # bench 1
```

### Stage 3: sequences

Designed in [#31](https://github.com/nornforge/norn/issues/31). Named sequences in the same file switch
channels in a fixed order with fixed waits, e.g. to start a device in its bootloader: hold BOOT0, pulse reset,
release BOOT0. A reset pulse is just a short sequence, so `cycle` stays a plain off/on.

- Steps address channels by `label` and `activate` or `deactivate` them; a new file-only field
  `inverted: true` per channel describes NC wiring once.
- At most 16 steps; `wait` takes integer milliseconds, at most 16384 (2¹⁴, about 16 s); longer waits are several steps.
  A sequence therefore lasts at most about 4 minutes.
- The server runs a sequence and reserves only the channels it uses. A run that fails deactivates all of
  them; a successful run leaves them as its last step did.
- Checked when the file is loaded, like the tags: unknown labels, `protected` channels, invalid waits.
- No templates: identical devices get copies of the sequence.

### Stage 4: the server validates with the schema

The schema is embedded into `norn` and checked at startup, after the YAML has been decoded. The rules then exist
once, in the schema; the Go check for the purposes goes away. Go keeps only what the schema cannot express:
unique labels and the comparison with the device.

```go
//go:embed norn-config.schema.json
var schemaJSON []byte
```

`go:embed` cannot reach files outside the package directory, so the schema moves next to the code that embeds
it (e.g. a small package `schema/` with an `embed.go`); the published path stays the same.

The error then names the path in the document. The YAML decoder also gives the line number, so both are kept:

```text
Error: norn.yaml: at '/channels/1': additional properties 'lable' not allowed
```

Cost: the schema library and its dependencies (`golang.org/x/text`, `dlclark/regexp2`) become part of `norn`.

### Stage 5: generate the file with `norn-client config init`

Writing the file by hand risks typos and wrong indentation. A generator avoids both: it asks the running server
which channels exist and writes a complete, annotated file.

![Generating the configuration from the running server](diagrams/generator.svg)

```sh
norn-client --url http://lab2-pi:8080 config init \
    --location "Lab 2.14, desk A" \
    --description "O3C/O3R soak setup" \
    --label 2=O3C-71 --device 2="O3C .71" --purpose 2=power \
    --label 5=O3C-2G --supply 2=psu-a --supply 5=psu-a \
    > norn.yaml
```

- **Flags:** one per field, named like the key in the file and in `norn-client tag` (`--label`, `--device`,
  `--purpose`, `--supply`, `--console`), each taking `<channel>=<value>` and repeatable. The value is
  everything after the first `=`, so it needs only the quoting of the shell.

- **Source of the channels:** `/api/v2/info` gives the channel range. The generator does not need the serial port,
  so it also works while the service is running, and from another machine.
- **Existing tags:** `/api/v2/channels` returns the tags the server currently uses, so the generator can start
  from them instead of from scratch, and running it again does not lose descriptions.
- **Output:** every channel of the device appears, untagged ones with a comment, so the file shows what can still
  be filled in. The schema line is written at the top.
- **Check before writing:** the result goes through the same checks as in the server (stage 4), so the generator
  never writes a file the server would refuse.

#### Why `yaml.Node` and not `text/template`

With a template, quoting is up to the template author, and ordinary descriptions break the file:

```go
tmpl := template.Must(template.New("").Parse("device: {{.}}\n"))
tmpl.Execute(os.Stdout, "O3C .71 # bench")
```

```text
device: O3C .71 # bench    → valid, but the value is "O3C .71"; "# bench" is silently lost
device: Port: 3            → yaml: mapping values are not allowed in this context
```

Building a `yaml.Node` tree leaves quoting to the encoder and still allows comments:

```go
key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1",
    HeadComment: "# channel 1: not tagged yet"}
```

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/nornforge/norn/main/schema/norn-config.schema.json
# Generated by norn-client config init from device 0.1.2 (channels 1-8)
location: Lab 2.14, desk A
channels:
  # channel 1: not tagged yet
  1: {}
  2:
    label: O3C-71
    device: 'O3C .71 # bench'
    purpose: power
```

## Open questions

- **Sequences ([#31](https://github.com/nornforge/norn/issues/31)):** the open points of the design are tracked
  in the issue.
