---
name: test-coverage
description: "Find code that no test runs and say which tests to add first."
tags: [testing, coverage]
---

# Test coverage

Run the tests with coverage turned on and sort the files by lines missed. Start with code that handles money, sign-ins or deletes. Ignore generated code and simple getters.

For Go, run `go test -coverprofile=cover.out ./...` and then `go tool cover -func=cover.out`. For Python, run `pytest --cov` and read the report for missed lines. For JavaScript, run the test runner with its coverage option.

A high percentage is not the goal. A file at 90% can still miss the one branch that matters, so read the missed lines rather than the number. Prefer one test that checks real behavior over several that only touch lines. When a bug is fixed, add the test that would have caught it, even if coverage was already high. Fixtures in `conftest.py` that build large objects make every test slow, so keep `conftest.py` small.
