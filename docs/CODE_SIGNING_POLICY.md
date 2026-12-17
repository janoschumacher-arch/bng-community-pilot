# Code signing policy

The current public pilot is unsigned. SignPath Foundation has not accepted
this project and no Foundation signature is claimed. Applying for the free
Open Source programme and enabling release signing are separate steps.

The intended signable products are the Windows client and its own native
DirectPlay helper, built from this repository. Game files and separately
installed third-party binaries are outside the signing scope.

Janos, the repository owner, is the proposed release approver. Authors and
reviewers are the maintainers listed through repository access. Their actual
SignPath roles and multi-factor authentication must be confirmed during
onboarding. Each production signing request is intended to require a human
approval. Codex is a development tool and is not a human approver.

The Windows build workflow uses a GitHub-hosted runner, pins tool versions
and records the source commit. A future signing workflow must first sign the
newly built helper, verify it, embed it in the client and then sign the
client. The final ZIP and checksums are generated after those steps. This
repository must never silently label a failed signing attempt as successful.

The proposed service attribution, to activate only after acceptance, is
"Free code signing provided by SignPath.io, certificate by SignPath Foundation".

Read PRIVACY.md for portal, lobby and game network access, local storage and
the voluntary diagnostic export. UNINSTALL.md describes removal. Public
release notes state the actual signature status of the downloadable bytes.
