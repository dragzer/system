# Dictionary management

The dictionary module is used to maintain frequently changing enumeration drop-down options in the system (such as gender, email source, business status, etc.) to avoid hard-coding enumeration values ​​in the front-end page.

- **Menu**: Platform Management → Dictionary Management (code: `system_dict`, `route_path = /platform/dictionaries`, component `/system/dict/index`)
- **Data table**: `sys_dict_type` (dictionary type), `sys_dict_item` (dictionary item)

:::note Is the dictionary platform level or tenant level?
In the current implementation, all dictionary management interfaces carry `Platform: true` (`system:dict:*`), which is a global dictionary maintained uniformly by the platform - `sys_dict_type` / `sys_dict_item`, a standard option for system-wide sharing. This is different from the "independent dictionary for each tenant" of some domestic frameworks. During secondary development, please be careful not to isolate the dictionary by tenant by default.
:::

## 1. Core fields

### Dictionary type (`sys_dict_type`)

| Field | Description |
| --- | --- |
| `code` | Type encoding, used for business codes and front-end values, such as `user_sex` |
| `name` | Chinese name, such as "gender" |
| `display_type` | Front-end display control type prompt, `'segmented'` (segment selector) and `'dropdown'` (drop-down box) are used in the seed data |
| `enabled` | Whether to enable |
| `is_system` | Whether the system has a built-in type |
| `remark` | Description |

### Dictionary entry (`sys_dict_item`)

| Field | Description |
| --- | --- |
| `dict_type_id` | Dictionary type ID |
| `label` | Display text (such as "male") |
| `value` | Actual storage value (such as `male`), no duplication is allowed under the same type (survival data dimension) |
| `color` | Label color (such as `blue`, `pink`, `green`) |
| `css_class` | Custom style class name |
| `sort` | Display order |
| `enabled` | Is it optional? |
| `is_default` | Is it the default item? |
| `remark` | Remarks |

## 2. Built-in seed dictionary

Boot SQL (`plugin.sql`) will automatically complete the following two dictionary types and their items (idempotent insertion, no duplication):

- **`user_sex` (Gender, `display_type = 'segmented'`)**:
  - Male `male` (blue, default)
  - Female `female` (pink)
  - Confidential `unknown` (the early seed is "unknown", and the boot SQL will update its label to "confidential")
- **`mail_source` (email source, `display_type = 'dropdown'`)**:
  - Invitation email `invite` (blue, default)
  - Verification code email `verify` (green)

## 3. Interface list

| Operation | method | path | Permission requirements | Description |
| --- | --- | --- | --- | --- |
| List of dictionary types | GET | `/api/system/dictionaries` | `Platform` + `system:dict:query` |  |
| Add new dictionary type | POST | `/api/system/dictionaries` | `Platform` + `AnyOf: system:dict:create, system:dict:manage` | Compatible with old merged permission code `system:dict:manage` |
| Modify dictionary type | PUT | `/api/system/dictionaries/:id` | `Platform` + `AnyOf: system:dict:update, system:dict:manage` |  |
| Delete dictionary type | DELETE | `/api/system/dictionaries/:id` | `Platform` + `AnyOf: system:dict:delete, system:dict:manage` |  |
| List of dictionary items | GET | `/api/system/dictionaries/:id/items` | `Platform` + `system:dict:item:query` |  |
| Add new dictionary item | POST | `/api/system/dictionaries/:id/items` | `Platform` + `AnyOf: system:dict:item:create, system:dict:manage` |  |
| Modify dictionary item | PUT | `/api/system/dictionary-items/:id` | `Platform` + `AnyOf: system:dict:item:update, system:dict:manage` | Note that the path does not have the `dictionaries` prefix |
| Delete dictionary item | DELETE | `/api/system/dictionary-items/:id` | `Platform` + `AnyOf: system:dict:item:delete, system:dict:manage` | Same as above |
| Get dictionary items by encoding | GET | `/api/system/dictionary-values/:code` | **Just log in** (no permission code, no Platform restrictions) | Use it to pull down the drop-down options on business pages, personal profile pages, etc. |

:::warning The dictionary interface is a typical example of the derivation of `AnyOf` and `MenuCode`
Because `system:dict:manage` is also in `AnyOf`, button synchronization will generate two buttons `system:dict:create` and `system:dict:manage` at the same time. The belonging page candidate of `system:dict:manage` is `[system_dict_manage, system_dict, system]`, and the longest matching `system_dict` exists, so it is correctly hung under the dictionary management page. This is why `TestGoldenButtons` of `internal/menuperm/golden_test.go` does a gold sample test on the attribution page of each permission code.
:::

## 4. Front-end usage suggestions

- `GET /api/system/dictionary-values/:code` (encapsulated in `api/system.ts`) is used to pull options in the form, and any logged-in user can call it. There is no need to open `system:dict:query` for ordinary characters.
- The dictionary entry's `color` can be passed directly to the `color` attribute of Ant Design's `Tag`.
- Pay attention to the existing data before deleting or changing the value: `value` of the dictionary item has often been saved as a coded value by the business table (or like `sys_user.gender`, `male`/`female`/`unknown` is mapped to `1`/`2`/`0` through `GENDER_CODE_TO_NUMBER` and stored in `SMALLINT`). `value` will not automatically migrate historical data. It is usually only recommended to change `label` or deactivate old items.
