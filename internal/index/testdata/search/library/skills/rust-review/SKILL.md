---
name: rust-review
description: "Review Rust code for ownership, lifetimes and unsafe blocks."
tags: [rust, review]
---

# Rust review

Run `cargo clippy` and read every `unsafe` block. Check that borrowed values don't outlive their owners, and that errors are handled with `?` instead of `unwrap`.
