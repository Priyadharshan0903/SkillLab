---
name: sql-tuning
description: "Find slow PostgreSQL queries and suggest indexes."
tags: [database, postgresql, performance]
---

# SQL tuning

Run `EXPLAIN ANALYZE` on the slow query. Look for sequential scans on large tables and suggest an index. Never run a migration without asking.
