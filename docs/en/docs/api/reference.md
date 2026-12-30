---
title: Interface Reference (OpenAPI)
---

import ApiReference from '@site/src/components/ApiReference';

# Interface reference (OpenAPI)

This page is a list of OpenAPI 3.0 specification rendering interfaces generated based on the assembled routing tables of each edition. By default, it displays **full** edition (core `system` + `notice` + `member`), which can be switched to **standard** (`system` + `notice`) or **core** (core `system` only). The original text of the specification can be downloaded by clicking on the upper right corner.

- Routing zero-drift check for the core repository: `cd server && go run ./cmd/gen-api` (only covering the pure core tree, the product is `server/api/openapi/openapi.json`).
- The full specification of the assembled edition is protected by `website/openapi/<edition>.json` of `dragzer/build` (for the update process, see the repository `docs/golden-sop.md`), and is uploaded together with the release product when released.
- This page reads `dragzer/build/website/openapi/<edition>.json` and is copied from `build/website/scripts/sync-assets.mjs` to `static/openapi/` before building.

For the grouping service description of each interface, please see the interface document page under the same column (such as [Authentication and permission interface](/api/auth-rbac), [Business plugin interface](/api/plugins)).

<ApiReference />

<ApiReference />
