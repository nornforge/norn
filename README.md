# Controlling Relays from Go



[![GitHub go.mod Go version of a Go module](https://img.shields.io/github/go-mod/go-version/nornforge/norn.svg)](https://github.com/nornforge/norn)
[![Go Reference](https://pkg.go.dev/badge/github.com/nornforge/norn.svg)](https://pkg.go.dev/github.com/nornforge/norn)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](https://opensource.org/licenses/Apache-2.0)
![example workflow](https://github.com/nornforge/norn/actions/workflows/go.yml/badge.svg)

This pure Go implementation allows one to control the outputs off the [Waveshare Pico Relay B](https://www.waveshare.com/wiki/Pico-Relay-B)

![Waveshare Pico Relay B](doc/assets/waveshare-pico-relay-b.jpg)

## Intro

Sometimes control is needed. This project aims to provide control over the eight relays attached to the Raspberry Pi Pico µC. The project is split into two parts one part is the firmware and the other one is the command line client to set the state from a connected host device.


## Intended use

Norn is meant for switching loads in development and test setups, for example the power supply of a
device under test, from hosts and networks that are trusted.

It is not meant for, and must not be relied on in, applications where a relay that switches unexpectedly,
or does not switch, can endanger people or cause damage. It is not a safety component:

- The state reported for a relay is the state the firmware last set. The relay contacts are not read back.
- The electrical limits are those of the relay board; see the
  [Waveshare Pico Relay B documentation](https://www.waveshare.com/wiki/Pico-Relay-B).
- How the relays behave on power-up, restart and errors is defined by the firmware and described in the
  [firmware README](https://github.com/nornforge/firmware#relay-states).

### Access control is up to the operator

Norn offers neither authentication nor encryption, on the serial port as well as in the REST API.

- Whoever can write to the serial port can switch every relay and send the device into its bootloader,
  where new firmware can be installed.
- Whoever can reach the REST API of `norn server` can switch every relay. Requests are plain HTTP.
- `norn server` listens on `127.0.0.1` by default, so only programs on the same host reach it. Binding it
  to another address with `--bind` makes the relays reachable for everything that can connect to that
  address. Only do that on a network you trust, or put a reverse proxy that authenticates and encrypts
  in front of it.

## Firmware

The firmware can be found in the separate [firmware](https://github.com/nornforge/firmware) repository.

## Installation

On Linux (amd64 or arm64), the install script downloads the latest release, checks it against the checksums
of the release and installs `norn` and `norn-client` to `/usr/local/bin`, using `sudo` where needed:

```sh
curl -fsSL https://raw.githubusercontent.com/nornforge/norn/main/scripts/install.sh | sh
```

It also installs the bash completion of both programs. Options go after `sh -s --`:

```sh
curl -fsSL https://raw.githubusercontent.com/nornforge/norn/main/scripts/install.sh | sh -s -- --version v0.2.0 --prefix ~/.local
```

| Option             | Effect                                                          |
| ------------------ | --------------------------------------------------------------- |
| `--version <tag>`  | install this release instead of the latest one                  |
| `--prefix <dir>`   | install to `<dir>/bin` instead of `/usr/local/bin`              |
| `--no-completion`  | skip the bash completion                                        |

To run `norn server` as a service, see [the systemd documentation](doc/systemd.md).

## CLI

```
$ make all
```

builds `norn`, which talks to the device over its USB serial port, and `norn-client`, which talks to a
running `norn server`.

| Command                   | Effect                                                              |
| ------------------------- | ------------------------------------------------------------------- |
| `norn on <channel>`       | switch a relay on                                                   |
| `norn off <channel>`      | switch a relay off                                                  |
| `norn get <channel>`      | print the state of a relay, `1` for on and `0` for off              |
| `norn brightness <0-255>` | set the brightness of the status LED, `0` turns it off              |
| `norn version`            | print the version of the CLI and of the firmware                    |
| `norn boot`               | send the device into its bootloader for a firmware update           |
| `norn list`               | list the serial ports                                               |
| `norn server`             | serve the relays over the REST API described below                  |

On Linux, keep ModemManager from probing the device, and prefer a stable path to the serial port; both are
described in [doc/serialport.md](doc/serialport.md).

The serial port defaults to `/dev/ttyACM0`. Select another one with `--device` or the environment
variable `NORN_SERIAL_PORT`.

`norn on`, `off`, `get`, `brightness` and `version` give up with an error if the device does not respond
within two seconds; `--timeout` changes that. `norn server` uses the same timeout for each request it
passes on to the device.

`norn brightness` needs firmware v0.1.0 or newer. The device does not store the setting: after a restart
it uses its default again.

## REST API v1

The CLI can also server the Relays over an REST API, to control the output the easiest way is to use the `curl` command line utility. The purpose of this interface is to be compatible with [labgrid's](https://github.com/labgrid-project/labgrid/blob/master/labgrid/driver/power/rest.py) REST API.

```
Rest interface for controlling power port, using PUT / GET on a URL.

  NetworkPowerPort:
      model: rest
      host: 'http://192.168.0.42/relay/{index}/value'
      index: 3

  Will do a GET request to http://192.168.0.42/relay/3/value to get current
  relay state, expecting a response of either '0' (relay off) or '1' (relay
  on), and a PUT request to http://192.168.0.42/relay/3/value with request
  data of '0' or '1' to change relay state.
```

### PUT request

To turn off the output number `8` use the following command

```sh
curl -i -X PUT -d 0 http://127.0.0.1:8080/api/v1/relay/8/value
```

The command line option `-i` is to print out the http response, the parameter `-X PUT` is used to send a `PUT` request. The option `-d 0` is used to set the output to `off` use `-d 1` to set the output to the `on` state.

### GET request

In case one wants to read the current value of the output a `GET` request is used

```sh
curl -i http://127.0.0.1:8080/api/v1/relay/8/value
```

### URL structure

There are only a few elements which are dynamic within the URL: `http://<hostname>:<port>/api/v1/relay/<channel>/value`

- **hostname or ip**, Which the server binds to
- **port**, The TCP port the service is listening to
- **channel**, The relay channel to read from or to manipulate

## REST API v2

The API version 2 serves as a JSON API. It has `/api/v2/info`, `/api/v2/channels` and, to change tags, `/api/v2/channels/<n>`. The returned JSON is pretty self explaining

```sh
curl -s http://127.0.0.1:8080/api/v2/info | jq
{
  "server": {
    "version": {
      "major": 0,
      "minor": 3,
      "patch": 0,
      "prerelease": "",
      "metadata": "",
      "string": "0.3.0"
    }
  },
  "device": {
    "version": {
      "major": 0,
      "minor": 1,
      "patch": 0,
      "prerelease": "",
      "metadata": "",
      "string": "0.1.0"
    }
  },
  "channels": {
    "min": 1,
    "max": 8
  }
}
```
The curl command line option `-s` is to suppress the download status information. We also pipe the output to jq for a better readability.

If the firmware reports a version that is not a semantic version, the numbers are `0` and `string` holds the version as the device sent it.

### Tags: location and channel names

The server can describe where the device is and what is attached to its channels. The tags are kept on
the host in a YAML file, given with `norn server --config <file>` or the environment variable `NORN_CONFIG`;
the device knows nothing about them. All keys are optional:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/nornforge/norn/main/schema/norn-config.schema.json
location: "Lab 2.14, desk A"
description: "O3C/O3R soak setup"
channels:
  2: { label: O3C-71, device: "O3C .71", purpose: power, supply: psu-a, console: "ser2net:2000" }
  5: { label: O3C-2G, device: "O3C 2GB .69", purpose: power, supply: psu-a, console: "ser2net:2002" }
  8: { label: host, device: "this Raspberry Pi", purpose: power, protected: true }
```

| Key       | Meaning                                                                                       |
|-----------|-----------------------------------------------------------------------------------------------|
| `label`   | short name of the channel, unique across all channels; not a number like `2`, so it cannot be mistaken for a channel index |
| `device`  | what is attached to the channel                                                               |
| `purpose` | `power` (switches the supply of the device), `reset` (drives its reset line) or `boot-mode` (drives a pin that selects how it boots, e.g. BOOT0) |
| `supply`  | the power supply the channel is on; a short on one channel can pull down the others on it     |
| `console` | where the serial console of the device is, e.g. a ser2net port                                |
| `protected` | `true`: the channel can be neither switched nor tagged over the API, e.g. the supply of the host itself |

When tags are written over the API (see below), the server adds `updated_at` and `updated_by` to the channel.

The first line points editors to the [JSON schema](schema/norn-config.schema.json) of the file; with the
[YAML extension](https://marketplace.visualstudio.com/items?itemName=redhat.vscode-yaml) VS Code then completes
the keys and marks misspelt ones while you type. The schema is also part of the release archive.

The server refuses to start if the file has an unknown key or purpose, tags a channel the device does not
have, gives two channels the same label, or uses a number as label. On `SIGHUP` (`systemctl reload norn`) it reads the file again; if
the new file has one of these mistakes, the server reports it and keeps the tags it had.

`/api/v2/info` then contains `location` and `description` in `device`. `/api/v2/channels` lists all
channels with their tags and whether they are on:

```sh
curl -s http://127.0.0.1:8080/api/v2/channels | jq -c '.[]'
{"index":1,"on":false}
{"index":2,"on":true,"label":"O3C-71","device":"O3C .71","purpose":"power","supply":"psu-a","console":"ser2net:2000"}
...
```

`norn-client list` prints the same list as a table:

```text
CHANNEL  STATE            LABEL   DEVICE             PURPOSE  SUPPLY  CONSOLE
1        off
2        on               O3C-71  O3C .71            power    psu-a   ser2net:2000
...
8        on (protected)   host    this Raspberry Pi  power

```

#### Writing tags

With `norn server --allow-tag-write` (or `NORN_ALLOW_TAG_WRITE=true`) clients can change `label`, `device`,
`purpose` and `console` of a channel; the server writes them to the `--config` file, keeping its comments.
`supply` and `protected` can only be changed in the file.

```sh
norn-client tag 2 --label O3C-71 --device "O3C .71" --console ser2net:2000
norn-client tag 2 --console ""     # remove one tag
norn-client tag 2 --clear          # remove label, device, purpose and console
```

`norn-client tag` stores `user@host` as `updated_by`; the server does not check it. Over REST,
`GET /api/v2/channels/<n>` returns a channel with an `ETag`, and `PATCH /api/v2/channels/<n>` takes a JSON
merge patch (a string sets a tag, `null` removes it) with that ETag in `If-Match`:

```sh
curl -s -X PATCH http://127.0.0.1:8080/api/v2/channels/2 \
  -H 'If-Match: "3f2a…"' -H 'Content-Type: application/merge-patch+json' \
  -d '{"console": "ser2net:2000", "updated_by": "ci"}'
```

| Status | When |
|---|---|
| `204` | written; the response carries the new `ETag` |
| `400` | unknown field, a file-only field, or not a string or `null` |
| `403` | writing is not enabled, or the channel is `protected` |
| `409` | the file was edited by hand since the server read it: reload the server first |
| `412` | the tags were changed since the `ETag` was read |
| `422` | the result would be refused by the server, e.g. a label used twice or an unknown purpose |
| `428` | `If-Match` is missing |

A protected channel can still be read; switching it over `/api/v1` returns `403`.

The design, the split of the checks between schema and server, and the planned generator for the file are
described in [doc/architecture/channel-tags.md](doc/architecture/channel-tags.md).


## Systemd activation

In case you are satisfied with the results you can run the `norn` server as a systemd service. The details are described in the [docs](doc/systemd.md)

## Releases

Pushing a version tag such as `v1.2.3` runs the tests and publishes a GitHub release.
For each of `linux_amd64` and `linux_arm64` it contains:

- `norn_<version>_linux_<arch>.tar.gz`, holding `norn`, `norn-client` and the systemd unit
- `norn_<version>_linux_<arch>.tar.gz.cdx.json`, the software bill of materials (SBOM) of that archive in
  [CycloneDX](https://cyclonedx.org) format

A single `norn_<version>_checksums.txt` holds the SHA-256 checksums of all files.

Archives and SBOMs carry a signed [build provenance attestation](https://docs.github.com/en/actions/concepts/security/artifact-attestations).
To check that an archive was built by this repository's release workflow, run
`gh attestation verify norn_<version>_linux_<arch>.tar.gz --repo nornforge/norn`.

## License

This software is licensed under the [Apache License Version 2.0](LICENSE)