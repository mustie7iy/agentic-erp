# ADR-0032: Build, release and supply chain

**Status:** accepted (2026-10-16, product owner, T39)

## Context
Releases are container images promoted through dev, staging, a canary cell
and all cells (06 §6.9), but nothing built an image: CI built the CLI only,
the image scan §6.5 lists did not exist, no binary knew its version, and no
deployment could tell an image this repository built from any other. The
three binaries (`erp-server`, `erp-router`, the `erp` CLI) are pure Go
and already build bit for bit the same from the same commit
(`CGO_ENABLED=0`, `-trimpath`, an empty build id).

## Decision

**Images.** One image per binary, built by ko from `.ko.yaml` with no
Dockerfile, on `gcr.io/distroless/static-debian12:nonroot` pinned by the
digest of its multi-platform index: no shell or package manager, uid 65532,
CA certificates and time zones included. Platforms linux/amd64 and
linux/arm64. The weekly run fails when the tag has moved off the pinned
digest, so a new base comes in a reviewed change. ko builds one binary and
platform at a time (`--jobs=1`): three of the binaries compile `api/gen`,
about 3 GB each with an empty cache, and two at once stopped CI's 7938 MiB
runner (2026-10-27).

**Reproducible.** Layers are dated at the epoch and the binaries carry no
path or build id, so an image's digest is a function of the commit and
`.ko.yaml`. CI builds every image twice, each with empty Go and ko caches
of its own, and fails unless the digests match: on a pull request for
linux/amd64 only, which fits the runner's disk, and in the weekly run (and
before a release, by starting it) for both platforms.

**Version in the binary.** `internal/platform/buildinfo` reports the
release version stamped at link time (`ERP_VERSION`, `devel` when unset)
and the commit Go records. The servers log both when they start and serve
them on their admin listener (`GET /version`); the CLI prints them
(`erp version`).

**SBOM and scan.** ko writes an SPDX SBOM per image. grype scans each SBOM
(the Go modules) and the pinned base image (its Debian packages) and fails
on a high or critical vulnerability that has a fix; accepted exceptions go
in `.grype.yaml` with a reason and an expiry, which review enforces (grype
does not). ko's SBOM does not list the Go standard library, where most Go
advisories are: govulncheck covers it, and the modules, in the code that is
called, on every push and again weekly. The weekly run repeats both scans
on `main`.

**Signature.** Images are signed with cosign using a key in AWS KMS
(`cosign sign --key awskms:///<key ARN>`), not keyless signing: keyless
signing would record the repository and workflow identity in Sigstore's
public transparency log, and this repository is private; KMS keeps the
signing key with the deployment's other keys (ADR-0018, ADR-0019). Nothing
is written to a transparency log: `release/signing-config.json` names no
Sigstore service. Every image, each multi-platform index and each
per-platform image, carries a signature and two attestations signed by the
same key: its SPDX SBOM, and SLSA v1 build provenance written by
`scripts/provenance.sh` (the commit, the workflow run, the base image and ko
version). GitHub's own artifact attestations are not used: for a private
repository they need GitHub Enterprise Cloud, and they would sign with
another key than the one deployment trusts. `scripts/sign-images.sh` does
all three. The key is configuration, not code:

| Setting | Where | Value |
|---|---|---|
| `ERP_COSIGN_KEY` | release workflow (signs) | `awskms:///arn:aws:kms:<region>:<account>:key/<id>`, an asymmetric `ECC_NIST_P256` `SIGN_VERIFY` key |
| `ERP_COSIGN_PUBLIC_KEY` | delivery and the clusters' admission policy (verify) | the same KMS reference, or the exported public key |

The release role may only `kms:Sign` and `kms:GetPublicKey` with it; the
delivery role only `kms:GetPublicKey`. The key comes with T40's
infrastructure; until then the signing tests use a cosign key pair made for
the test.

**Checked before deployment.** `scripts/verify-image.sh` accepts an image
only by digest, with a signature, an SBOM attestation and a provenance
attestation by the release key, and provenance naming `ERP_EXPECTED_COMMIT`
(required; `any` skips the check on purpose) from a clean checkout. `cosign
verify` alone would take an attestation for a signature, so it looks for an
image signature (type `cosign/sign/v1`) itself; the clusters' admission
policy (T40) must require that type as well, not only the key. The release
workflow runs it on what it pushed, delivery runs it again before a rollout
(T40), and the clusters admit only images signed with the key. CI's signing
job proves the round trip on every push against a registry made for the
job, with a key pair made for the run: signed images pass, and another key,
another commit, a tag, a missing signature, attestations without a
signature and provenance from uncommitted changes are refused.

**Versions and changelog.** Semantic `vX.Y.Z` tags on `main`, `0.y.z` until
the pilot and `1.0.0` at its go-live. Major: an accepted contract break (a
commit since the last tag added or changed an entry of
`api/breaking-accepted.txt`, even if a later one removed it), from 1.0 on; minor: a
migration, a contract change or any commit that is not a `Fix:`,
`Refactor:`, `Tests:` (or the older `Test:`), `CI:`, `Plan:`, `Tracker:`,
`Process:` or `Release:`; patch otherwise (`scripts/next-version.sh`; the
person releasing may name the version instead). The changelog is generated
from the commit history by git-cliff (`cliff.toml`, `scripts/changelog.sh`),
grouped by kind (added, fixed, changed) and, within a kind, by tracker item;
tests, CI, plans, tracker, process and release commits are left out. Commit
subjects keep the house style (a sentence naming the T-number, with those
prefixes); §6.9 says so rather than Conventional Commits.

**Who releases.** A manual dispatch of `.github/workflows/release.yml` from
a green `main` commit, approved by a second person through the protected
`release` environment (deployments from `main` only, "Prevent self-review"
on), which also holds the signing key reference, the AWS role the workflow
assumes to use it (its trust policy pinned to that environment) and a GitHub
App for the changelog pull request. The workflow builds the images at that
commit with the version stamped in and scans them, then pushes the same
build (reproducible, so the same digests, which it checks) tagged with the
version only, never a moving tag; signs and attests them, verifies what it
pushed, then tags the commit it built and publishes the GitHub Release with
the generated notes, the image digests and the SBOMs. `CHANGELOG.md` gains
the release's entry through a pull request (`Release: changelog for
vX.Y.Z`), since `main` is protected and the tag already names the built
commit; the App opens it because pull requests opened with the workflow's
own token start no CI. A run that failed after the tag is dispatched again
with the same version and goes on from the tag. No release on every merge
until T40's delivery and rollback exist.

The work is split in T39a (this ADR, images, buildinfo, the reproducibility
gate, the scan), T39b (signing, attestations, `verify-image.sh`) and T39c
(versions, changelog, the release workflow).

## Alternatives
- **A Dockerfile with a multi-stage build.** It works, but reproducibility
  then depends on the builder image, BuildKit's timestamps and the cache; ko
  builds Go images reproducibly by design and writes the SBOM.
- **Keyless signing (Sigstore, GitHub's OIDC identity).** No key to keep or
  rotate, but every signature publishes the repository and workflow names in
  a public log.
- **Conventional Commits with release-please.** It reads versions from
  commit types, but the history and every lane's habits use another
  convention, which git-cliff can read as it is.
- **An image scan of the pushed image only.** It finds the same issues one
  step later, after the image exists in a registry.

## Consequences
- CI builds the images on every push (about two minutes, twice for the
  gate) and fails on a reproducibility break or a fixable high
  vulnerability; a vulnerability without a fix is reported, not blocking.
- A new distroless digest, ko or grype version is a reviewed change.
- The KMS key, its policy and the clusters' admission policy are T40's
  infrastructure; T39b's tests sign with a local key.
- Without a transparency log or a timestamp authority a signature carries no
  trusted time: if the KMS key is ever compromised, signatures made before
  cannot be told from those made after, so every image signed with it is
  re-signed with a new key and the old one is no longer trusted.
- Go records the commit of the repository it finds a `.git` directory in; a
  build inside a git worktree (whose `.git` is a file) stamps the enclosing
  repository's commit instead. CI and releases build from a clone.

## Amendment (2026-10-19, T55, ADR-0044)

One scoped cgo exception: `erp-analytics` embeds DuckDB (C++) and is built
with `CGO_ENABLED=1` on distroless `cc` pinned by digest
(`gcr.io/distroless/cc-debian13:nonroot` since ADR-0044's amendment of
2026-11-01). It keeps everything else this ADR requires: `-trimpath`, an empty
build id, the double build with matching digests, an SBOM (which then lists
the DuckDB library and the base image's glibc), the grype scan, the
signature and `verify-image.sh`. The exception covers that binary only:
`erp-server`, `erp-router` and `erp` stay `CGO_ENABLED=0` on
`static-debian12`, and a cgo import in any of them fails the build. The
scope is narrow because the binary is narrow: read-only access to the
bucket's `analytics/` prefix, no database credentials, reachable only from
`erp-server` over mTLS (ADR-0033). Any other cgo binary needs its own ADR.
Built outside ko, which does not cross-compile cgo: a pinned multi-stage
`deploy/images/erp-analytics.Dockerfile` with docker buildx (T55h).
`scripts/images.sh` builds it after ko's images (T55p), one platform at a
time (each compiles `api/gen` in a few GB of memory), each an OCI archive
dated at the epoch without buildx attestations; it joins them into one
OCI index it writes itself, so the index's digest is known before any
push and `crane push --index` must report the same one, and lists the
index and its images in `images.txt` like ko's. syft writes each image's
SBOM (Go modules, DuckDB, the cc base's packages), its first package the
image's digest, and the index gets one naming its images, so
`sign-images.sh` signs and attests them unchanged. `images-reproducible.sh`
gives each of its two builds a docker-container buildx builder of its
own, removed with its cache; `image-scan.sh` scans the SBOMs and the cc
base; `base-image-current.sh` checks the builder and the cc base besides
ko's; the provenance names both. The release pushes, signs and verifies
it with the others, so a cell's `release.json` takes `images.analytics`
from the release's `images.txt` like every other image.
`scripts/test-images.sh` checks these scripts with fake tools.

## Amendment (2026-10-21, T73a, ADR-0052)

A fourth ko image: `erp-web`, the web workspace, built from `./cmd/erp-web`
in `.ko.yaml` like `erp-server`, `erp-router` and `erp` (`CGO_ENABLED=0`,
`-trimpath`, empty build id, distroless static), through the same double
build, SBOM, grype scan, cosign signature and attestations and
`verify-image.sh`; `release.json` names it as `images.web` (an
`erp-web` repository in ECR), and `TestStaticBinaries` holds it to no cgo.
Its static files (the stylesheet and the one vendored script, htmx, pinned
by SHA-256 and checked at startup and in a test) are embedded in the
binary, served under content-hashed names; the image holds nothing else.
It takes no part in the cgo exception.

## Amendment (2026-10-28, T72i): the release signs the upstream images it copies

The upstream images the cells run in the platform's namespaces (PgBouncer,
NATS: `deploy/images/upstream.txt`, ADR-0035) are copied by every release
and signed like the platform's own. Decided by this ADR's signing design;
no new mechanism:

- **Where in the release.** After the pushed images are checked against the
  scanned build, the release logs in to tooling's ECR and runs
  `scripts/mirror-images.sh` with `ERP_RELEASE_REGISTRY` (the registry's
  host, a variable of the `release` environment): each pinned digest is
  copied into `erp-<name>`, tagged with its upstream tag, its SBOM written
  by syft, and appended to `images.txt`, so `sign-images.sh` signs it and
  attests its SBOM and provenance, `verify-image.sh` checks it before the
  release goes on, and the GitHub Release lists it with its SBOM. crane and
  syft are `images.sh`'s versions, installed outside the checkout.
- **Copy provenance.** The image is a copy, not a build, so its SLSA v1
  provenance says so: build type
  `https://github.com/mustie7iy/agentic-erp/mirror-images@v1`, the source,
  tag and digest copied and the reference it was copied to as external
  parameters, the source `oci://<source>:<tag>` by digest as a resolved
  dependency. `mirror-images.sh` writes that part; `sign-images.sh`
  completes it with what the build provenance says of the release (its
  commit as the other resolved dependency, whether the checkout was clean,
  the workflow, the run and the version) and attests it in place of the
  build provenance, type `slsaprovenance1`, as for any image. The statement's
  subject is the image's digest, which is the source's: the copy keeps it.
- **Verification.** `verify-image.sh` tells a copy from a build by the build
  type. A copy's provenance must name the image's own digest. Every release
  pinning the same upstream digest attests the same image again, so a copy
  passes when one of its provenances names the expected commit from a clean
  checkout, the other releases' provenances counting neither way (a failed
  release's would otherwise refuse the digest until its pin changed), while
  a built image, whose digest
  changes with every commit, must still name that commit alone. An image
  whose provenances say both copy and build is refused. So a promotion
  (`verify-image.sh` on each image of `release.json` with its commit)
  accepts a cell's `images.pgbouncer` and `images.nats` only as the copies
  the release at that commit made of its pins.
- **Checked by** `scripts/test-mirror-images.sh` (the deploy checks), against
  a local registry with a key made for the test: the copy signed with its
  copy provenance at the release's commit beside a built image with its
  build provenance, two releases verifying for either commit and not a
  third or one from uncommitted changes, and refusals of a copy naming
  another digest, an image both copy and build, a build attested at two
  commits, and two copies of one digest or an unreadable one. The test's
  crane is the release's (v0.21.7), and the release refuses to sign with
  `PROVENANCE`, the tests' stand-in for `provenance.sh`, set.
  `mirror-images.sh DRY_RUN=true` plans the real list's copies without a
  registry, which the test runs on `deploy/images/upstream.txt`.

Until 2026-10-31 the upstream images were not scanned by grype in the
release: their pins were reviewed as code changes (ADR-0035), and whether a
release should also fail on a fixable vulnerability in them was left to the
product owner (T72i's report). The product owner then decided it should, as
built in the amendment of 2026-10-31.

## Amendment (2026-10-29, batch 21 review): the release's own images in tooling's ECR, and erp-temporal

Three findings of T72i's review (tracker, `review:batch21`), as built:

- **One release registry.** The release pushed the platform's images to
  `ghcr.io/<owner>/agentic-erp/erp-*`, but a cell's `release.json` takes
  only `<registry>/erp-<name>` (`promotion-checks.sh`) and the clusters'
  `erp-release-signed` admits only the hosts of `release.registries`,
  tooling's ECR (ADR-0035): no release's own image could be pinned or
  admitted. The release now logs in to tooling's ECR before it pushes and
  pushes, signs, attests, verifies and lists every image there, under
  `ERP_RELEASE_REGISTRY` (refused unless it is a host alone), each binary
  into its `erp-<name>` repository of `modules/ecr`, as the upstream copies
  already were. Decided by ADR-0035 (one ECR repository per binary, the
  release role pushes to ECR, the clusters pull from it) and by this
  ADR's rule that what is verified and deployed is the pushed digest:
  ghcr is dropped, not kept beside ECR, since nothing pulls from it and a
  second copy would be signed for nobody; the workflow no longer asks for
  `packages: write`. `scripts/test-images.sh` holds the release to it:
  every image a release builds or copies lands in a repository
  `modules/ecr` creates and every repository gets one, under the names
  `promotion-checks.sh` requires, every image a `release.json` names is
  one of them, and `release.yml` pushes and copies into
  `ERP_RELEASE_REGISTRY` and names no other registry.
- **erp-temporal is built.** `release.json` and erp-cell require
  `images.temporal` from `erp-temporal`, which ADR-0035 (T40c4) defines as
  the platform's own binary (`temporal/cmd/erp-temporal`, Temporal's server
  with the platform's authorization, a Go module of its own) "built,
  signed and attested with the platform's own", but nothing built it and
  ECR had no repository for it. `scripts/images.sh` now builds it with ko
  from `temporal/` (ko finds builds in its working directory's module
  only), with a configuration written from `.ko.yaml`'s base and
  platforms, so the base stays pinned once and the scan, the base check
  and the provenance cover it unchanged: static, `-trimpath`, an empty
  build id, one build at a time, listed after the four and before
  erp-analytics, with ko's SBOMs; no version is stamped, as the module
  has no `buildinfo`. `modules/ecr` gains `erp-temporal`, and changes to
  `temporal/go.mod`, `go.sum` or `cmd/` run the image checks
  (`scripts/ci-changes.sh`). It is not an upstream image, so it is not in
  `deploy/images/upstream.txt`.
- **Checks fail closed.** A check run inside `if` or `!` whose tool fails
  must refuse, never pass: `verify-image.sh` asserts a built image's clean
  checkout positively (`all(sourceModified == false)`), where
  `select(sourceModified != false)` read a jq error as clean; and the same
  class is fixed in `provenance.sh` (a failed `git status` read as a clean
  checkout), `sign-images.sh` (an SBOM it could not read was skipped, which
  could hide a second SBOM of an image), `next-version.sh` (a failed git
  read as no release yet, no commit or no migration) and
  `promotion-checks.sh` (a failed `git show` read as a file never there, so
  a drill's record could be rewritten as new). Each has a test with the
  tool made to fail. Left as they are, since their failure is closed
  already: `mirror-images.sh`'s tag lookup (a failed lookup copies, and the
  copy's digest is checked after), `signing-roundtrip.sh`'s `git status`
  (a failure takes the stricter commit check) and the `rev-parse -q
  --verify` tag tests of `changelog.sh` and the release workflow.

## Amendment (2026-10-31, PO, T72i review): the release scans the upstream images it copies

The product owner decided (2026-10-31) that a release fails on a fixable
high or critical vulnerability in an upstream image it copies, as it does
for the platform's own. No new mechanism: the same scan, threshold and
exceptions.

### As built

- **Where.** `scripts/image-scan.sh` scans each pin of
  `deploy/images/upstream.txt` after the platform's SBOMs and bases:
  `grype registry:<source>:<tag>@<digest> --platform linux/arm64` with the
  same `--fail-on high --only-fixed --config .grype.yaml` and the grype
  `scripts/ci-tools.sh` pins. The release runs `make image-scan` in its
  first image step, "built and scanned before anything is pushed", so a
  vulnerable pin fails the release before any image is pushed and before
  its copy is made, signed, attested or listed in `images.txt`: earlier
  than "before it is signed", which the decision asked for. Scanning in
  `mirror-images.sh`, just before each copy, was the alternative; it was
  not taken because the platform's images would already be pushed under
  the release's version, which the next attempt from the fixing commit
  usually computes again (`next-version.sh` counts from the last git tag,
  which a release writes last), and `modules/ecr`'s immutable tags would
  then refuse that push.
- **One reading of the list.** `scripts/lib/upstream.sh`
  (`upstream_images`, `upstream_platform`) reads the list, refusing a name
  that is not a repository name, a digest that is not sha256 and a list
  with no image, for both `image-scan.sh` and `mirror-images.sh`, so the
  scan covers exactly the pins and the platform the release copies. The
  release gives neither another list.
- **Everywhere `make image-scan` runs.** The scan is one script, so CI's
  image job, `weekly.yml` and `make ci-local` scan the pins too: a pin
  change (`deploy/images/`, an images path of `scripts/ci-changes.sh`, as
  is `scripts/lib/upstream.sh` now) is scanned on its own pull request,
  and a vulnerability published later in a pinned image shows in the
  weekly run before the next release meets it.
- **Exceptions** go in `.grype.yaml` as today, each with the
  vulnerability, the package, a reason and an expiry; an upstream finding
  is fixed first by moving the pin to a fixed upstream release (a reviewed
  change to `upstream.txt`), and only accepted when nothing in the cell's
  use of the image reaches it.
- **First upstream exception (2026-11-05, batch 56).** CVE-2026-109518
  (High) in apt and libapt-pkg7.0 3.0.3 of the pinned PgBouncer image,
  fixed in Debian 13's 3.0.4 (DSA-6607-1), is accepted until 2026-11-20:
  the tag's current build still carries 3.0.3, so there is no fixed pin
  to move to, and on the pinned linux/arm64 image nothing the chart runs
  reaches it (PgBouncer's binary and its library closure, and the reload
  sidecar's dash, cat, sha256sum and sleep, load no libapt-pkg; both
  containers are non-root on a read-only root with no capabilities, and
  the pod has no init container or hook). The `.grype.yaml` entry names
  the evidence; the tracker item pins a fixed image and removes it.
- **Second exception (2026-11-08, batch 56 fix forward).** CVE-2026-76844
  and CVE-2026-85091 (High) in zlib1g of erp-analytics's runtime base
  (distroless cc-debian13:nonroot) and of the PgBouncer pin, fixed in
  Debian 13's 1:1.3.dfsg+really1.3.1-1+deb13u1 (DSA-6613-1, per advisory
  aggregators; to confirm when pinning), are accepted
  until 2026-11-20 with the product owner's agreement: Google had
  published no fixed digest, nor PgBouncer a fixed build. Both flaws are in zlib's gzFile write path;
  erp-analytics loads no libz, and in PgBouncer only libcrypto loads it,
  importing the stream functions and no gz* function. The tracker item
  pins fixed digests and removes the entry.
- **Third exception (2026-11-15, batch 73).** CVE-2026-33630 and
  CVE-2026-69184 (High) in libcares2 1.34.5 of the PgBouncer pin, fixed in
  Debian 13's 1.34.9-1~deb13u1, are accepted by the product owner until
  2026-11-29: PgBouncer loads libcares for its DNS lookups, so this is a
  posture decision, not a "nothing reaches it" exception; nothing is
  deployed, the release scans again before it copies or signs, and
  PgBouncer resolves only the cell's database host. No PgBouncer build
  carries the fix yet; the tracker item pins one and removes the entry.
- **First and second removed (2026-11-16).** PgBouncer
  1.26.1-202611121015-trixie (linux/arm64 `sha256:2df7fa82...`; a dated
  build tag, not the moving 1.26.1, so the mirror's tag names one build)
  carries apt 3.0.4 and zlib1g 1:1.3.dfsg+really1.3.1-1+deb13u1, with the
  same entrypoint, user 998 and group 996; distroless cc-debian13:nonroot's
  index `sha256:cb87acc5...` carries the fixed zlib1g. Both are pinned and
  the apt and zlib1g entries are gone from `.grype.yaml`, so DSA-6613-1's
  scope no longer matters. The pinned grype finds no fixable high in either
  except PgBouncer's libcares2 (the third exception).
- **Fourth exception (2026-11-22, batch 88).** CVE-2026-19499 and
  CVE-2026-5435 (High) in glibc 2.41-12+deb13u4 (libc6 of erp-analytics's
  runtime base, distroless cc-debian13:nonroot `sha256:cb87acc5...`, and
  libc-bin of the PgBouncer pin, which carries libc6 too: see the next
  bullet), fixed in Debian 13's 2.41-12+deb13u5, are
  accepted by the product owner until 2026-11-29: both images load glibc, so
  this is a posture decision; nothing is deployed and the release scans again
  before it copies or signs. Neither image has a build carrying the fix yet;
  the tracker item pins fixed digests and removes the entries.
- **Fourth narrowed to PgBouncer (2026-11-23, batch 89).** The
  cc-debian13:nonroot tag now names index `sha256:532c7a94...`, which
  carries libc6 2.41-12+deb13u5; erp-analytics's runtime base is pinned to
  it. The pinned grype finds no fixable high in it on linux/amd64 or
  linux/arm64, and no high or critical finding of any fix state that
  `sha256:cb87acc5...` did not have. The `.grype.yaml` entries stay, for
  the PgBouncer pin alone: it carries both libc6 and libc-bin
  2.41-12+deb13u4, so they go when a PgBouncer build carries the fix.
- **Fifth exception (2026-11-23, batch 89).** CVE-2026-112314,
  CVE-2026-112320, CVE-2026-112321, CVE-2026-112322, CVE-2026-112323 and
  CVE-2026-119079 (High) in MIT Kerberos 1.21.3-5+deb13u1 of the PgBouncer
  pin (libgssapi-krb5-2, libk5crypto3, libkrb5-3, libkrb5support0), fixed in
  Debian 13's 1.21.3-5+deb13u2, are accepted by the product owner until
  2026-11-29 on the terms of the third and fourth: the libraries are in the
  image, so this is a posture decision; nothing is deployed and the release
  scans again before it copies or signs. No PgBouncer build carries the fix
  yet (the newest trixie tag is still the pinned build); the tracker item
  that pins a PgBouncer build for libcares2 also requires the fixed krb5 and
  removes these entries.
- **Third, fourth and fifth ended (2026-11-29, batch 101F).** PgBouncer
  is pinned to 1.26.1-202611251233-trixie (linux/arm64
  `sha256:a27b752f...`, again a dated build tag) in
  `deploy/images/upstream.txt`, the chart's test values and
  `scripts/failover.sh`, and the libcares2, libc6/libc-bin and MIT
  Kerberos entries are gone from `.grype.yaml`, which accepts nothing
  (`ignore: []`). The coordinator checked the registry and scanned the
  build on 2026-11-29: grype v0.120.1, with an empty exception file,
  finds no fixable high or critical in it; its one other finding,
  CVE-2026-135901 in login.defs and passwd, has severity Unknown, below
  the scan's threshold. The integration did not pull the image: the
  ship gate's `make image-scan` is the proof on the pinned digest. Not
  recorded, unlike the 2026-11-16 re-pin: that the build keeps the
  entrypoint and the user 998 and group 996 the chart runs it as
  (`deploy/helm/erp-cell/templates/pgbouncer.yaml`); to read from the
  image's configuration before a cell runs it.
- **Sixth exception (2026-12-05, imagefix).** CVE-2026-124709,
  CVE-2026-107494, CVE-2026-95692, CVE-2026-107496, CVE-2026-121482,
  CVE-2026-84786, CVE-2026-95691, CVE-2026-88823 and CVE-2026-107493
  (High) in OpenSSL 3.5.9-1~deb13u1, fixed in Debian 13's
  3.5.10-1~deb13u1, are accepted by the product owner until 2026-12-12 on
  the terms of the third to fifth: libssl3t64 of erp-analytics's runtime
  base, and libssl3t64, openssl and openssl-provider-legacy of the
  PgBouncer pin (27 `.grype.yaml` entries, each one advisory in one
  package at 3.5.9-1~deb13u1). main's full run of 2026-12-05 failed on
  them. No fixed upstream build is published: on 2026-12-05 the
  cc-debian13:nonroot tag names index `sha256:29ee7076...` and the
  newest PgBouncer trixie build (and the moving 1.26.1 and 1.26.1-trixie
  tags) is the pinned `sha256:a27b752f...`, both with 3.5.9.
  erp-analytics does not load libssl (ADR-0044); PgBouncer does, for
  TLS, so for it this is a posture decision; nothing is deployed and the
  release scans again before it copies or signs. erp-analytics's base is
  re-pinned in the same change to `sha256:29ee7076...` (linux/amd64
  `sha256:183a1ca2...`, linux/arm64 `sha256:519ca6af...`): grype v0.120.1
  finds in it on both platforms the findings of `sha256:532c7a94...` less
  libzstd1's CVE-2026-124851 (Low), so nothing new. The other findings in
  the two images are below the threshold or have no fix (PgBouncer's
  CVE-2026-135901 in login.defs and passwd is now Medium). The tracker
  item pins builds with 3.5.10 and removes the entries.
- **Seventh exception (2026-12-09, glibcscan).** CVE-2026-84243 and
  CVE-2026-136270 (High) in glibc 2.41-12+deb13u5, fixed in Debian 13's
  2.41-12+deb13u6, are accepted by the product owner until 2026-12-21 on
  the terms of the third to sixth: libc6 of erp-analytics's runtime
  base, and libc6 and libc-bin of the PgBouncer pin (4 `.grype.yaml`
  entries, each one advisory in one package at 2.41-12+deb13u5). main's
  full run of 2026-12-09 (48253324234, after batch 114 F) failed on
  them. No fixed upstream build is published: on 2026-12-09 the
  cc-debian13:nonroot tag names index `sha256:46bae195...`, which
  carries libssl3t64 3.5.10 but still libc6 deb13u5, and the newest
  PgBouncer trixie build is the pinned one. Both binaries load libc, so
  this is a posture decision: either advisory needs an attacker who can
  already set the process's environment (LANGUAGE, OUTPUT_CHARSET), the
  second also setuid programs to run; nothing is deployed and the
  release scans again before it copies or signs. The base is not
  re-pinned here: `sha256:46bae195...` would end erp-analytics's part of
  the sixth exception but not this one, and the tracker item of the
  sixth pins it. The tracker item of this one pins builds with deb13u6
  and removes the entries.
- **The base re-pinned, the sixth exception renewed for PgBouncer
  (2026-12-09, opensslscan).** erp-analytics's runtime base moves from
  `sha256:29ee7076...` to index
  `sha256:147226966a55b5d45e282d5c504872f2b0abcc2ef2a3a7eba44f8e175f872bdd`
  (linux/amd64
  `sha256:c1d567fe26771fdc8e105374fd74518b8c0b0835854e50002155f8bf0c5b3136`,
  linux/arm64
  `sha256:ae86cfdd20a20af711771de2c7a6fcaeb6d3afb510f54f687782708d698bd281`),
  which the cc-debian13:nonroot tag names on 2026-12-09, the tag having
  moved again after the seventh exception was written. The product
  owner approved the re-pin to the build with the OpenSSL fix
  (2026-12-09); the newest build was taken, not `sha256:46bae195...`,
  because it also carries the glibc fix: libssl3t64 3.5.10-1~deb13u1
  and libc6 2.41-12+deb13u6. The coordinator scanned it with the pinned
  grype as `scripts/image-scan.sh` does (`--only-fixed --fail-on high`)
  and an empty configuration: "No vulnerabilities found". So
  erp-analytics's part of the sixth and of the seventh exception ends
  and its base needs none of `.grype.yaml`'s entries. No entry is
  removed, each being one advisory in one package at one version, which
  PgBouncer carries too: the 27 OpenSSL entries and the 4 glibc entries
  stay for the PgBouncer pin alone, and both comments say so. PgBouncer
  has no fixed build on 2026-12-09 (the pinned build is still the
  newest; the 1.26.1 tag carries libssl 3.5.9 and libc6 deb13u5), so
  its pin is unchanged and the product owner (2026-12-09) accepts the
  nine OpenSSL advisories in it until 2026-12-21 instead of 2026-12-12,
  for that new reason and on the same terms: PgBouncer loads libssl for
  TLS, nothing is deployed, and the release scans again before it
  copies or signs. The glibc entries keep their date, 2026-12-21. The
  step did not pull the image: the ship gate's `make image-scan` is the
  proof on the pinned digest. The two tracker items pin a PgBouncer
  build with 3.5.10 and deb13u6 and remove the entries.
- **Sixth and seventh ended (2026-12-16, pgbrepin).** main's full run
  49757954777 failed in Image scan on CVE-2026-150246 (High) in
  login.defs and passwd 1:4.17.4-2 of the PgBouncer pin, fixed in
  Debian 13's 1:4.17.5-0+deb13u1. CloudNativePG published
  1.26.2-202612161030-trixie on 2026-12-16 (the 1.26.2 and 1.26.2-trixie
  tags name the same index), and PgBouncer is re-pinned to it: index
  `sha256:8f0205cc5aa3d5ee98a28183f41459a4d47cf83c7fa1a9b93ee19734d5c3e18d`
  in `scripts/failover.sh`, linux/arm64
  `sha256:533517e48de3e2a92907fe008e683e886258818f1b1c3cfff73062e9f4e01374`
  in `deploy/images/upstream.txt` and the chart's test values (linux/amd64
  `sha256:633d5f131509fbac4b553bb0f35ef5f8e7844634dd2a0cf2dd1c31d551b3f3d7`,
  for the record). The step pulled the arm64 image by digest and read its
  packages: passwd and login.defs 1:4.17.5-0+deb13u1, libssl3t64, openssl
  and openssl-provider-legacy 3.5.10-1~deb13u1, libc6 and libc-bin
  2.41-12+deb13u6, pgbouncer 1.26.2-1.pgdg13+1; it keeps the entrypoint
  `/usr/bin/pgbouncer` and runs as pgbouncer, uid 998 and gid 996, which
  the chart (`deploy/helm/erp-cell/templates/pgbouncer.yaml`) sets. So
  the 27 OpenSSL and the 4 glibc entries go, before their date
  (2026-12-21), as the product owner's terms for both said; no other
  image needed them (erp-analytics's base carries the fixed versions
  since 2026-12-09), and `.grype.yaml` accepts nothing again
  (`ignore: []`). PgBouncer 1.26.2 (2026-12-15) is a security release
  (ten CVEs, among them a packet of one client reaching another's server
  connection in transaction pooling, which the cells use) with no changed
  setting or default; its behaviour changes refuse an empty SCRAM
  password, an over-long password and an over-long SCRAM nonce, none of
  which the chart's or the failover rehearsal's configuration
  (`auth_type = scram-sha-256`, an `auth_file` with passwords, no
  `auth_query`) relies on.
- **NATS re-pinned to 2.15.4; the module one release behind (2026-12-16,
  pgbrepin; decided by default, for the product owner to overrule).** With
  PgBouncer fixed, the same scan failed next on the NATS pin
  (2.15.1-scratch, `sha256:104c96a9…`): its nats-server is built with
  go1.27.2, which carries GO-2026-7037, GO-2026-7038, GO-2026-7051 and
  GO-2026-7052 (High, fixed in Go 1.27.5). 2.15.2-scratch and
  2.15.3-scratch are built with go1.27.3 and go1.27.4; the first clean
  build is 2.15.4-scratch (released 2026-12-15, image built 2026-12-16):
  index `sha256:0991889c3f87631b510ecdf0cd0a93cc119bd4107c07f992419a1bd9349c6f7f`,
  linux/arm64
  `sha256:9c78ea5975570023624596399c5e9ba31ac4eba131118cd0b003fcd08239ed71`
  (go1.27.5, nats-server v2.15.4; the same entrypoint, command and ports as
  2.15.1's), pinned in `deploy/images/upstream.txt` and the chart's test
  values, on which the pinned grype finds nothing. No exception was
  added. The rule that go.mod's nats-server is the image's version could
  not be kept: v2.15.4's go.mod requires Go 1.27 (v2.15.1 to v2.15.3
  require 1.26.0), and the repository is on Go 1.26, whose move (go
  directive and so GODEBUG defaults, erp-analytics's builder pin, the
  tools `scripts/ci-tools.sh` builds, golangci-lint v2.5.0, which refuses
  a Go 1.27 module) is a step of its own. So the rule now reads: the
  module follows the image except while the image's release needs a newer
  Go than the repository's, when it takes the newest release that does
  not; go.mod's nats-server moves from v2.15.1 to v2.15.3 (with what tidy
  needs: nats.go v1.55.0, jwt v2.8.3, nkeys v0.4.17, klauspost/compress
  v1.20.4, antithesis-sdk-go v0.9.0-default-no-op; the go directive and
  toolchain unchanged). **Residual risk:** `scripts/nats-checks.sh` and
  the bus's tests exercise 2.15.3's server code while the cells run
  2.15.4. 2.15.4's release notes change no setting the chart relies on
  (TLS `verify_and_map` with SPIFFE users, publish and subscribe
  permissions, the JetStream file store); its one permission change
  (a subscribe permission of `*` no longer lets `>` through) is stricter,
  as is 2.15.3's (wildcard characters inside a token are no longer
  wildcards), so the refusals the checks prove can only hold more firmly.
  The tracker leaf that moves the repository to Go 1.27 returns the
  module to the image's version.
- **The govulncheck exception renewed (2026-12-08, batch 113 S).**
  GO-2026-6974 in `temporal/` (`.govulncheck.yaml`) ran out on
  2026-12-07 and failed batch 113 S's ship gate; the product owner
  renewed it until 2026-12-21 for a new reason: still no stable Temporal
  server release after v1.32.1, only v1.33.0 release candidates.
- **The govulncheck exception removed: Temporal server v1.33.0 (2026-12-18,
  temporal133, product owner "proceed as recommended").** Temporal
  released v1.33.0 on 2026-12-17, and `temporal/` takes it (`go get` and
  `go mod tidy` there): OpenTelemetry moves from v1.45.0 to v1.47.0, the
  version that fixes GO-2026-6974, so its entry is removed and
  `.govulncheck.yaml` lists no exception (`exceptions: []`); govulncheck
  v1.9.0 finds no called vulnerability in either module. With it came
  Temporal's api v1.64.3 and sdk v1.49.0 (the root's own SDK version, so
  the root's client needs no change), pgx v5.13.0 and protobuf v1.36.12.
  `go.temporal.io/auto-scaled-workers` comes down to the pseudo-version
  v1.33.0 requires (v0.0.0-20261113173819-782664acf475): the module's own
  requirement, v0.2.0-1.32.0.158.0 from v1.32.1, sorts above it and lacks
  the fields v1.33.0 uses, so the build fails. v1.33.0 no longer registers
  the SQL plugins itself (its own command imports each); erp-temporal's
  `main.go` imports PostgreSQL's, the store of the cells and of the schema
  tool, and only its test build imports SQLite's, the tests' in-memory
  store, so the binary no longer carries SQLite.
  **Go 1.27 for `temporal/` alone.** v1.33.0's go.mod requires go 1.27.5,
  so `temporal/go.mod`'s go directive is 1.27.5 (its toolchain line goes);
  the root stays on Go 1.26, whose move is a tracker leaf of its own. The
  go command switches to go1.27.5 by itself in `temporal/` (GOTOOLCHAIN
  auto, the toolchain fetched from the module proxy on first use): ko's
  build of erp-temporal in `scripts/images.sh` (so the image's Go is
  1.27.5; its build and scan are the batch gate's), and deploy.yml's
  temporal job, whose setup-go reads `temporal/go.mod`. An analyser built
  with Go 1.26 refuses Go 1.27 code (staticcheck and govulncheck:
  "requires newer Go version"; golangci-lint v2.5.0 even when built with
  1.27, on the standard library's export data), so `scripts/ci-tools.sh`
  builds a second set into its `temporal/` directory with `TEMPORAL_GO`
  (go1.27.5, which must equal `temporal/go.mod`'s go directive, so a bump
  there changes the script and with it CI's cache key): golangci-lint
  v2.16.0, the newest release (2026-12-09), and the root's staticcheck,
  govulncheck and gosec versions. `scripts/each-module.sh` puts
  `MODULE_TOOLS/<module>` first on the path in a module below the root,
  and fails a module with no such directory rather than run the root's
  tools there; `scripts/ci-local.sh` and ci.yml's static job set
  `MODULE_TOOLS`, and weekly.yml's `go run` builds govulncheck with each
  module's own Go. deploy.yml's temporal job, `scripts/temporal-checks.sh`
  and ci-local's run of it take golangci-lint v2.16.0 (held equal to
  ci-tools.sh's by `scripts/ci-local-tools.sh`), which finds nothing in
  `temporal/` under `.golangci.yml`; the root keeps v2.5.0.
  **Fix forward (review:batch136).** The switch above was not CI's: setup-go
  sets `GOTOOLCHAIN=local`, so on `main`'s full run 50559378625 the go
  command in `temporal/` was the root's go1.26.12 and refused the go.mod
  (staticcheck through `scripts/each-module.sh`, which loads packages with
  the go command whatever Go the analyser was built with, and ko's build in
  the signing round trip; deploy.yml's helm job, which builds erp-temporal
  for `check-config`, the same; govulncheck, gosec, the image builds of the
  test, weekly and release workflows never got that far). Every step that
  enters a module now runs its go there with `GOTOOLCHAIN` set to that
  module's release, read by one helper, `scripts/lib/module-go.sh`, from
  its go.mod (the toolchain line, else the go directive, which must name a
  release): `scripts/each-module.sh` in each module below the root,
  `scripts/images.sh`'s ko build, `scripts/helm-checks.sh`'s build and
  `scripts/temporal-checks.sh`; `scripts/ci-tools.sh` checks `TEMPORAL_GO`
  against the same helper. A named toolchain is an exact release fetched
  as the golang.org/toolchain module and checked against the checksum
  database, never a switch to whatever a go.mod asks for; the root's
  `GOTOOLCHAIN` is the caller's, unchanged. `scripts/ci-local.sh` runs its
  gates with `GOTOOLCHAIN` naming the root's release, so a step that
  reaches `temporal/` with the root's Go fails locally as on GitHub, and
  `scripts/test-each-module.sh` refuses a script that enters `temporal/`
  without the helper and a workflow step that enters it directly.
  **Schema.** v1.33.0 moves the PostgreSQL visibility schema from 1.14 to
  1.15 (generated columns and indexes for the TemporalPriorityKey and
  TemporalFairnessKey search attributes); the persistence schema stays
  1.19. The `erp-temporal-schema` hook Job (pre-install, pre-upgrade)
  applies every embedded version above a database's (`setup-schema`), so
  the first release with this binary brings visibility to 1.15 before
  the engine's pods roll; nothing is deployed yet. **The workflow tests'
  server.** `scripts/install-temporal-cli.sh` stays on Temporal CLI
  1.10.1, whose development server is Temporal 1.32.2. Nothing in
  ADR-0012, ADR-0035 or 06 holds the tests' server to the cells' version:
  the tests check the root's workflows through the root's SDK (v1.49.0,
  the version v1.33.0 itself builds with), which speaks to both. CLI
  v1.11.0 (2026-12-17) carries server v1.33.0; moving to it is a reviewed
  change of that script's version and hashes, not made here.
  **Checked by** `scripts/test-each-module.sh` (a module's own tools
  first in that module alone, the path unchanged without `MODULE_TOOLS`, a
  module with none refused; ci-local.sh and ci.yml set it, weekly.yml
  builds with `go run`), erp-temporal's tests (serve on SQLite, the schema
  on PostgreSQL), and `scripts/temporal-checks.sh`.
- **Checked by** `scripts/test-images.sh` with a fake grype: every pin,
  PgBouncer's and NATS's, scanned once by digest on `linux/arm64` with the
  threshold and `.grype.yaml`; a fixable high in a pin fails the scan; a
  finding the configuration lists passes (a configuration of the test's
  own, `GRYPE_CONFIG`, so the case does not hang on the real file's
  expiring entries; the fake matches the CVE alone, so this proves the
  configuration is read, not grype's package matching); and `release.yml`
  runs `make image-scan`, without `continue-on-error`, in a step before
  every step that pushes, copies or signs, giving the mirror no other list
  and the scan no other configuration (no workflow sets `GRYPE_CONFIG`).
  `scripts/test-mirror-images.sh` checks the shared reader's refusals
  through `mirror-images.sh`. Not checked by the tests: real grype against
  the real pins, which pulls them; `make image-scan` in `make ci-local` and
  CI's image job do that. Not yet known: whether pulling NATS from
  Docker Hub anonymously on every image job meets its pull limits on
  shared runners; if it does, an authenticated pull is the remedy.
- **govulncheck exceptions (2026-11-23, batch 91).** govulncheck, which
  covers the Go modules and the standard library that the SBOM scan does
  not, gets time-boxed exceptions in the style of `.grype.yaml`'s, with the
  expiry enforced rather than left to review. `scripts/vulncheck.sh` runs
  the pinned govulncheck with `-format json ./...` in each module (through
  `scripts/each-module.sh`, the same line in `scripts/ci-local.sh`, ci.yml
  and weekly.yml) and hands the result to `cmd/vulngate`, which fails on
  every finding whose trace reaches a vulnerable function (the
  symbol-level findings text mode fails on) unless `.govulncheck.yaml`
  lists that GO- id for that module (its directory: `.` or `temporal`)
  with an `expires` date not yet past in UTC, and a `reason`. An expired
  entry fails the gate, and so does one that no called vulnerability of
  its module matches, so a stale entry is removed rather than left to
  cover a later finding; an entry naming no module of the repository (or not as a clean directory: `temporal`, not `./temporal`), a
  missing field or a scan that is not symbol-level cannot be checked and
  fails too. The first entry: GO-2026-6974 (AttributeValueLengthLimit
  bypass via U+FFFD runes, published 2026-11-23) in otel/sdk and otel/trace
  v1.45.0 of `temporal/`, fixed in v1.47.0, accepted until 2026-12-07 under
  the product owner's delegation of 2026-11-23 (for review on 2026-11-27).
  otel/sdk v1.47.0 needs otel/log v1.47.0, and no Temporal server release
  (v1.32.1, v1.33.0-168.0, v1.33.0-169.0-rc.20261121112244) builds with
  that log API, so `temporal/` cannot take the fix. The root module is on
  v1.47.0 and needs no entry. erp-temporal is built, signed and attested
  as an image and runs in every cell (ADR-0035), so this is not a "nothing
  ships it" exception: the bug lets a span attribute exceed the configured
  length limit in Temporal's tracing, which the erp-cell chart exports
  nowhere (it sets no trace exporter for erp-temporal), and discloses no
  data; nothing is deployed yet. The tracker item pins a Temporal server
  that takes otel ≥ 1.47.0 and removes the entry by that date. **Checked
  by** `cmd/vulngate`'s tests (accepted, refused, expired at the end of
  its day in UTC, unused, another module's entry, every refusal of the
  file and the stream), `scripts/test-vulncheck.sh` (the wiring, with a
  fake govulncheck and files of its own; no workflow sets
  `GOVULNCHECK_EXCEPTIONS`) and `scripts/test-each-module.sh` (all three
  call sites go through the gate).
