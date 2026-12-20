# Architecture: signed releases and `norn flash`

Status: proposed

Releases of `norn` and of the [firmware](https://github.com/nornforge/firmware) carry a build provenance
attestation, but nothing checks it unless the user runs `gh attestation verify` by hand. It also rests on
elliptic curves alone. This document describes a second, independent signature and a command, `norn flash`,
that checks both before it writes an image to the board.

## Goals

- A flaw found in one signature algorithm is not enough to get a forged firmware image accepted. This covers
  quantum computers as well as a conventional break of elliptic curves or of ML-DSA.
- Taking over the GitHub account or the release workflow is not enough either.
- Checking is the default and needs no additional tool and no login.

Not goals:

- Protecting a board from somebody who has USB access to it. The RP2040 has no signature check in its
  bootloader: it runs any image that is copied onto it. See [Pico 2](#stage-4-pico-2-rp2350) for what changes there.
- Flashing images built locally. They are still copied by hand, as described in the firmware README.
- Protection against a break of SHA-256. Both signatures cover SHA-256 checksums.

## Decisions

| Question | Decision | Rejected alternative, and why |
|---|---|---|
| Second signature | ML-DSA-65 (FIPS 204), in addition to the attestation | Ed25519: elliptic curves again, so a break could affect both signatures. SLH-DSA: rests on hash functions only, but the Go standard library does not have it |
| Where is the ML-DSA key? | With the maintainer, encrypted, never on GitHub | A secret of the release workflow: whoever controls the workflow could then produce both signatures |
| What is signed? | The checksum file, which lists the image and the SBOM | Each file: more signatures to handle, no gain. The file names contain the version, so a signature cannot be reused for another release |
| Which signature must be valid? | Both; no option skips one | Either one: an attacker would only have to break the weaker one |
| Checking the attestation | In `norn`, with [sigstore-go](https://github.com/sigstore/sigstore-go) | Calling `gh`: has to be installed and logged in, even for public repositories |
| Checking ML-DSA | `crypto/mldsa` from the Go standard library | A third-party module: not needed since Go 1.27 |
| Signing | `openssl pkeyutl` (OpenSSL 3.5 or later) in a script | A signing command in `norn`: users would get code that only the maintainer needs |
| Writing the image | Copy it onto the USB drive of the bootloader | `picotool`: another program to install |

### What sigstore-go costs

`norn` is built from 7 modules today, a test program that only checks an attestation from 67. That program is
18.7 MB, `norn` is 7.8 MB (linux/amd64, stripped). More dependencies also mean more code that has to be
trusted. In return, the check does not depend on the key of one person. `norn-client` and `pkg/norn` do not
import it, so the firmware does not get any larger.

## Releasing

1. The maintainer pushes a tag. The workflow builds and attests as today, but leaves the release as a **draft**.
2. The maintainer runs `scripts/sign-release.sh <version>` locally. It
   1. downloads the files of the draft,
   2. checks the attestations with `gh attestation verify`, including that they name the release workflow, the
      tag and the commit the tag has in the **local** clone (`--source-digest`),
   3. checks the files against the checksum file,
   4. signs the checksum file, which asks for the passphrase of the key,
   5. uploads the signature as `<checksum file>.mldsa` and publishes the release.

Step 2 matters: without it, the maintainer would sign whatever GitHub hands out.

With immutable releases enabled, files cannot be added after publishing. This is why the signature has to be
uploaded to the draft.

### Keys

- There are two key pairs: one in use and one spare, stored in a different place. Both public keys are
  compiled into `norn` and are part of this repository.
- If the key in use is lost, the spare signs the next release, which adds a new spare.
- If a key is stolen, a new `norn` release drops it. Installed versions keep accepting it until they are
  updated. The attestation still protects them, as the thief would need access to GitHub as well.

## `norn flash`

```
$ norn flash
Device:     /dev/ttyACM0, firmware v0.1.2
Release:    v0.2.0
Signature:  valid (ML-DSA-65, key 1)
Provenance: valid (nornforge/firmware, release.yml, v0.2.0)

All relays switch off while the board is updated. Continue? [y/N] y
Writing to /run/media/user/RPI-RP2 ... done
Firmware v0.2.0 is running
```

1. Read the firmware version from the device. If the port is not available, stop and point to
   `norn server`, which may be using it.
2. Find the release: the latest one, or the one given with `--version`. An older release than the one installed
   is only accepted with `--version`.
3. Download the checksum file, its signature and the image into memory.
4. Check the ML-DSA signature, then the checksum of the image, then the attestation. The attestation must name
   the release workflow of `nornforge/firmware` **and the tag of this release**.
5. Ask for confirmation; `--yes` skips the question.
6. Send the bootloader command and wait for the drive. The firmware switches all relays off first.
7. Compare the board on the drive (`INFO_UF2.TXT`) with the family ID in the image. On a mismatch, write nothing.
8. Write the image that was checked, from memory, and wait until the device reports the new version.

Everything that can fail because of the release or the network happens before step 6, while the old firmware
is still running. If a later step fails, the board stays in the bootloader, and `norn flash` can be run again:
it then finds the drive instead of the serial port. A board without Norn firmware is flashed the same way,
after its boot button was pressed.

`norn` does not mount the drive. Without a desktop that does, it waits for the drive, then names the device
to mount and stops.

Releases published before the ML-DSA signature existed are refused. They can still be installed by hand.

The check needs access to `api.github.com` and to the Sigstore trust root. Without it, `norn flash` stops.

## Installing `norn` itself

`norn flash` is only as trustworthy as the `norn` that runs it. `scripts/install.sh` checks checksums from the
same release, which detects a broken download but not a forged release. It will check what the host allows:

- the ML-DSA signature, if OpenSSL 3.5 or later is installed. The public key is in the script.
- the attestation, if `gh` is installed and logged in.

A check that fails stops the installation. If neither is possible, the script says so and continues. The script
itself comes from GitHub over HTTPS, so the first installation still trusts GitHub.

## Stages

### Stage 1: repository settings

In `norn` and `firmware`, no code:

- a tag ruleset for `v*` that forbids moving and deleting tags

Immutable releases are enabled in stage 2, together with the draft workflow. With today's firmware workflow the
order of uploading and publishing has not been checked.

### Stage 2: sign releases

Draft releases, `scripts/sign-release.sh`, public keys and immutable releases in both repositories; checks in
`install.sh`.

### Stage 3: `norn flash`

The command as described above. `go.mod` has to move from Go 1.26.0 to 1.27.3: `crypto/mldsa` needs 1.27 and
the current sigstore-go needs 1.27.3. The firmware imports this module and has to follow.

Tests cover a valid release and, for each signature, a changed image, a changed checksum file, a missing
signature, an unknown key and an attestation for another tag, repository or workflow. Flashing is tested on a
board.

### Stage 4: Pico 2 (RP2350)

The RP2350 on the Pico 2 can check signatures itself. According to its
[datasheet](https://datasheets.raspberrypi.com/rp2350/rp2350-datasheet.pdf) (sections 5.1, 5.10 and 10.1):

| Feature | What it means here |
|---|---|
| Secure boot | The boot ROM only runs images signed with a registered key, also when they are loaded over USB. This closes the gap named under [Goals](#goals) |
| Algorithm | ECDSA on secp256k1 with SHA-256, fixed in the ROM. It is **not** post-quantum safe, so it does not replace the ML-DSA check on the host |
| Keys | Hashes of up to four public keys in one-time programmable memory |
| Rollback protection | The boot ROM can refuse images older than a version stored in the same memory |
| Encrypted boot | Keeps the firmware secret. Norn's firmware is public, so there is nothing to protect |

Enabling secure boot is **permanent**: such a board never runs unsigned images again, including ones its owner
built. It must therefore be an explicit choice of the owner, with a key of their choice, and never something
`norn flash` does on its own.

The firmware has no Pico 2 build yet. This stage starts with one, checked by `norn flash` exactly like the image
for the Pico. Secure boot follows as an option. Not checked yet: whether images built by TinyGo can be signed for
it. The datasheet also advises running signed images from RAM, not from flash.

## Open questions

- Is the size of sigstore-go acceptable, or should the attestation be checked with `gh`?
- Can the firmware build be reproduced bit by bit? The maintainer could then compare the image with their own
  build before signing, instead of relying on the attestation.
