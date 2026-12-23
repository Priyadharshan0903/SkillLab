---
name: sql-migrations
description: "Plan schema migrations that can run while the app is up."
tags: [database, migrations]
---

# SQL migrations

Add a column as nullable first, fill it in batches, then add the constraint. Never rename a column in one step. Review the lock each statement takes.
