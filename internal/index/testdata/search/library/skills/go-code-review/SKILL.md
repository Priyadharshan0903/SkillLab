---
name: go-code-review
description: "Review Go changes for errors, races and style."
tags: [go, review]
---

# Go code review

Run `go vet` and `go test -race`. Look for ignored errors, goroutines that never stop and shared maps without a lock.
