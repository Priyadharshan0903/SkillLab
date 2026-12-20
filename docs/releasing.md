# Releasing skl

## Publish a version

1. Merge everything that should be in the release into `master`.
2. Tag it and push the tag:

```sh
git switch master && git pull
git tag v0.1.0
git push origin v0.1.0
```

The Release workflow tests the code, builds `skl` for macOS and Linux, creates a GitHub release and updates the formula in `homebrew-tap`. People then get the new version with `brew upgrade skl`.

Never move or reuse a tag. If a release is broken, fix it and publish the next version.

## Choose the version number

| Change | Before 1.0 | From 1.0 |
| --- | --- | --- |
| Something people must act on, such as a renamed command or a changed file format | `0.1.0` to `0.2.0` | `1.0.0` to `2.0.0` |
| A new feature | `0.1.0` to `0.2.0` | `1.0.0` to `1.1.0` |
| A fix | `0.1.0` to `0.1.1` | `1.0.0` to `1.0.1` |

An older `skl` refuses a `.skilllab.json` that has settings or agents it doesn't know, and asks the person to upgrade. Treat a new setting as a new feature, never as a fix.

## Try a build without publishing

```sh
scripts/release.sh 0.1.0
```

This writes the archives, checksums and Homebrew formula to `dist/`.

## One-time setup

The workflow needs a public `homebrew-tap` repo under the same owner, and a key that can write only to it.

```sh
ssh-keygen -t ed25519 -N "" -C "skl releases" -f tap-key
gh repo deploy-key add tap-key.pub --repo <owner>/homebrew-tap --allow-write --title "skl releases"
gh secret set TAP_DEPLOY_KEY --repo <owner>/SkillLab < tap-key
rm tap-key tap-key.pub
```
