---
name: k8s-debug
description: "Debug Kubernetes pods that crash or never start."
tags: [kubernetes, debugging]
metadata:
  triggers: ["why is my pod crashing"]
---

# Debugging pods

Start with `kubectl describe pod` and read the events. For a crash loop, read the previous container's logs. Check resource limits, image names and readiness probes.
