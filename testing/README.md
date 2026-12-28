# PMM-QA (Percona Monitoring and Management Quality Assurance)

Automated tests and integration tools for Percona Monitoring and Management (PMM). This folder of the PMM repository is the central hub for validating PMM across different layers, from UI and CLI to package and upgrades.

## Overview

It is organized into several workspaces, each focusing on a specific area of PMM:

| Workspace                                       | Purpose                                                                     |
| ----------------------------------------------- | --------------------------------------------------------------------------- |
| [`e2e/`](./e2e/README.md)           | End-to-End tests for PMM Web UI and API.                                    |
| [`cli/`](./cli/README.md)                       | Automated tests for the CLI tool.                                           |
| [`package/`](./package/README.md)   | Validation of PMM Client package installation, configuration, and upgrades. |
| [`qa-integration/`](./qa-integration/README.md) | Environment setup                                                           |

## Getting Started

To learn about a specific area, please refer to the documentation within each folder:

- [Playwright E2E Tests](./e2e/README.md)
- [CLI Tests](./cli/README.md)
- [Package Tests](./package/README.md)
- [QA Integration](./qa-integration/README.md)
