# Common Components and CRUD Scaffolding

The front-end has precipitated a set of common components under `src/components/` that are highly consistent with the back-end resource interface agreement. The core one is **`ResourceCrudPage`** - list query, filtering, paging/tree display, start and stop switches, adding/editing drawer forms, deletion secondary confirmation, permission code button display and hiding, and field verification error echo are all built-in. Business pages often only need to write dozens of lines of configuration.

## 1. `ResourceCrudPage` (one-stop CRUD page)

Source code: `src/components/ResourceCrudPage.tsx`.

### 1.1 Minimum usable example

Assume that the backend has implemented the standard 5 interfaces of `/api/system/demo-tags` (see [Handwritten CRUD practice](/server/crud-tutorial)):

```tsx
import { ResourceCrudPage } from '@/components/ResourceCrudPage';

export function DemoTagPage() {
  return (
    <ResourceCrudPage
      title="Tag Management"
      description="Manage shared business tags"
      endpoint="/system/demo-tags"      // relatively baseURL('/api'), the component automatically spells /:id,/enabled
      createCode="system:tag:create"
      deleteCode="system:tag:delete"
      columns={[
        { dataIndex: 'name', title: 'Name' },
        { dataIndex: 'sort', title: 'Sort' },
        { dataIndex: 'enabled', title: 'Status' },
      ]}
      fields={[
        { key: 'name', label: 'Name', type: 'input', required: true, rules: [{ max: 64 }] },
        { key: 'color', label: 'Color', type: 'input' },
        { key: 'sort', label: 'Sort', type: 'number' },
        { key: 'enabled', label: 'Enabled', type: 'switch' },
      ]}
      defaultValues={{ sort: 0, enabled: true }}
    />
  );
}
```

:::note The Props field name and TS type are subject to the source code.
The Props interface name of `ResourceCrudPage` is the internal `interface Props` in the source code (the type name is not directly exported, but the component has exported `export function ResourceCrudPage(...)`). `ColumnConfig` requires **`dataIndex`** (string column field name, optional `key`, `width`, `align`, `labelMap`, `render`, etc.); the field name attribute of `FieldConfig` is **`key`** (not `name`), and the control type is `type` Union literal for `FieldType`: `'input' | 'textarea' | 'number' | 'password' | 'switch' | 'select' | 'tree-select' | 'segmented' | 'datetime' | 'icon' | 'image' | 'rich-text'`. `FieldConfig` supports `required`, `rules`, `extra` (description text below the control), `disabledOnEdit` (read-only when editing), `hiddenOnCreate`/`hiddenOnEdit`, `listOnly` (`enabled` The switch defaults to switching within the list), `optionLoader`/`optionDependencies` (cascade drop-down) and other rich options. You can use IDE auto-completion to view the source code `interface Props` and `interface FieldConfig`.
:::

### 1.2 Key Props classification quick check

| Classification | Props | Function and default value |
| --- | --- | --- |
| Interface and identification | `endpoint: string` (required) | Resource base path (such as `/system/roles`), the component requests `GET endpoint`, `POST endpoint`, `PUT endpoint/:id`, `DELETE endpoint/:id` by default according to the agreement, start and stop `PUT endpoint/:id/enabled` |
| Permission code | `createCode: string` (required), `deleteCode: string` (required) | Internal adjustment `hasAccessByCodes([code])` controls whether the "Add" button and "Delete" button are displayed (super management is true) |
| Show content | `title`, `description`, `columns` (required), `rowKey` (default `'id'`), `listClassName` | Header title, subtitle description, table column configuration |
| Forms and drawers | `fields: FieldConfig[]` (required), `defaultValues` (default `{ sort: 0, enabled: true }`), `hideCreate`, `hideDelete`, `createTitle` | Defines the form items in the drawer; default value is sort 0, enable true |
| Editing enhancements | `loadDetailOnEdit` (default false), `enrichRecordOnEdit`, `mapRecordValues`, `mapSubmitValues` | `loadDetailOnEdit = true` points-in-time editing first `GET ${endpoint}/:id` pulls details to backfill the form; `mapRecordValues` converts the data before entering the form (such as bytes to MB); `mapSubmitValues` performs reverse conversion before submission (such as MB to bytes); `enrichRecordOnEdit` can asynchronously merge additional data (such as the role has checked permission ID) |
| Drawer extension area | `drawerExtra` | Render additional content below the form. The signature is `(context: { editing, reloadDetail, reloadList }) => ReactNode`. It is suitable for independent modules such as "the user's social binding list" and "sub-table". |
| Search and filter | `searchMode` (default `'auto'`), `searchKeys` (default `['name', 'code']`), `searchPlaceholder`, `extraSearchFilters`, `extraQuery`, `statusFilterAfterExtra`, `createDefaultsFromFilters` | Keyword filtering and additional drop-down filtering; `extraQuery` fixed parameters carried with each list request; `createDefaultsFromFilters` prefills the current filtering value (such as the department ID selected in the department tree on the left) into the new form |
| Trees and cascades | `parentKey` (default `'parentId'`), `cascadeEnabled` (default false) | `cascadeEnabled` When the parent node is disabled, the cascade is grayed out and the local status of the disabled subtree is enabled. |
| Delete customization | `deleteLabel` (if changed to "Remove"), `deleteIcon`, `deleteConfirmation: { title(name), description?, okText? }`, `deleteSuccessMessage`, `deleteDisabled(record)`, `deleteDisabledReason(record)`, `onDelete(record)` | `deleteDisabled` can disable the deletion of specific rows and give `Tooltip` a reason (such as system built-in rows); `onDelete` replaces the built-in DELETE request (such as deleting by business code or calling the withdrawal invitation interface) |
| Row operations and callbacks | `rowActions` (default empty), `rowLabel`, `onChanged` | Custom row operation button; `onChanged` is triggered after any write operation (add/modify/delete/switch/row operation) is successful and can be used to refresh side statistics or permission cache |
| Details added | `reloadToken` | Increasing this token externally can force the page to re-fetch the list. |

### 1.3 Built-in detailed behavior

- **Empty list safety**: The component internally standardizes lists into arrays, and empty data renders empty tables instead of reporting errors.
- **Start/stop switch confirmation and tree cascading**: `statusSwitchConfirm` can configure the second confirmation before shutdown, and `statusSwitchDisabled(record)` can disable the start/stop switch of some rows (such as the built-in super management role).
- **Field error echo**: After `showFieldErrors` is turned on, the backend `40001` verification error can be mapped back to the corresponding form item for display below.
- **Unified list-cell hover tips (matching Roles → Remark)**: All list-cell hover hints must use Ant Design `Tooltip` (`placement="top"`), with the same appearance as `TableEllipsisTip` used by the Roles → Remark column; native HTML `title` attributes are forbidden on cells and tags. Plain text columns use `TableEllipsisTip` to reveal truncated content on hover; short-name tag groups (such as `AccountSurfaceTags` for Account Surface in Login Config / Social Config) wrap the cell in a `Tooltip` showing full names instead of per-tag native `title`.
- **Tree drop-down tool function**: The same file also exports several practical tools that can be reused directly:
  - `buildSelectTree(items, parentId?, renderTitle?)`: Construct flat `{ label, value, parentId }[]` into the tree structure required by AntD `TreeSelect` (`SelectTreeNode`);
  - `normalizeTreeSelectIds(value)`: Convert ordinary ID arrays or `labelInValue` (objects shaped like `{ value, label }` under `treeCheckStrictly`) arrays into pure `number[]`;
  - `searchTreeItems` (tree search filtering that preserves parent links), etc.

## 2. Other core common components

The following table lists the most commonly used off-the-shelf wheels for daily development in `src/components/`. Priority is given to reuse rather than reinvention:

| components | File | Purpose and features |
| --- | --- | --- |
| `DataTablePage` | `DataTablePage.tsx` | A lightweight/more customized list page skeleton, exporting `RowAction`, `DataTableSelectOption`, `DataTableQuery` types; built-in search area, reset button (`RotateCcw`), query button, combined with `ListPagePanel` and table column normalization `normalizeListColumns` |
| `ListPagePanel` / `TablePanel` | `ListPagePanel.tsx` / `TablePanel.tsx` | List page container and panel layout; `ListPagePanel` will render the `listBanners()` top banner extension slot provided by the plugin (see [Plugin front-end extension mechanism](/admin/plugin-ui)) |
| `FormDrawer` | `FormDrawer.tsx` | Universally add/edit the right drawer container, encapsulating the opening/closing animation, bottom confirm and cancel button, submit loading state and form layout |
| `RecordDetailDrawer` | `RecordDetailDrawer.tsx` | Read-only details drawer (field description list display), suitable for viewing log details and audit snapshots |
| `ResizableTable` | `ResizableTable.tsx` | AntD Table packaging component that supports drag-and-drop column width adjustment (including special test cases) |
| `TableActionGroup` | `TableActionGroup.tsx` | In-row table operation button group (automatic processing of main operation exposure, more operations folding into drop-down, icon/copy arrangement and permission filtering) |
| `TableEllipsisTip` / `AccountSurfaceTags` | `TableEllipsisTip.tsx` / `AccountSurfaceTags.tsx` | Unified list-cell hover tips using AntD `Tooltip` (matching Roles → Remark): the former reveals truncated text, the latter renders short-name account surface tags with full names in a cell-level tooltip |
| `RichTextEditor` | `RichTextEditor.tsx` | A rich text editor based on **Tiptap 3**, combined with **DOMPurify** for content XSS disinfection (used for announcement text, etc.); the server also has a hard upper limit of 1 MiB for text |
| `FileUploadModal` / `StorageImageUpload` | `FileUploadModal.tsx` / `StorageImageUpload.tsx` | Encapsulate the file upload pop-up window and store image selection/upload; automatically read `GET /api/system/upload-limit` internally to display the upload size limit and pre-verify on the frontend |
| `FileThumb` / `FilePreviewCell` / `FilePreviewOverlay` | `FileThumb.tsx` etc. | File thumbnails, table preview cells and image/attachment preview overlays |
| `AvatarCropModal` / `UserAvatar` / `DefaultAvatar` | `AvatarCropModal.tsx` etc. | Avatar cropping pop-up window, user avatar display (the default avatar when there is no avatar); avatar upload `/api/auth/avatar` |
| `IconPicker` | `IconPicker.tsx` | Icon selector in menu management (supports `lucide:*` icon selection, including elastic layer overlay) |
| `EntityTags` / `NameTags` / `PositionTags` | `EntityTags.tsx` etc. | Aggregation display of multi-value tags such as members/departments/positions (with `useTagOverflow` hook to collapse the excess) |
| `FormItemLabel` | `FormItemLabel.tsx` | Form label component with tooltip/prompt icon |
| `NumberStepper` | `NumberStepper.tsx` | digital step input |
| `SwitchSettingRow` | `SwitchSettingRow.tsx` | Switch setting row with title and description (common row style for tenant settings and preference panels) |
| `Page` | `Page.tsx` | Universal page title/breadcrumb container |
| `ThemeModeButton` | `ThemeModeButton.tsx` | Light and dark theme switch button |
| `InviteIssuedModal` | `InviteIssuedModal.tsx` | The result pop-up window after the invitation is successfully sent (showing the copyable invitation link, validity period and copy button) |

## 3. Tables and form extensions (`vxe-table`)

There is also table encapsulation based on vxe style under project `src/components/vxe-table/` (the development environment can preview basic usage and grouping headers through `/__vxe/base` and `/__vxe/group-header`). Just use `ResourceCrudPage` for regular CRUD; when you encounter ultra-wide complex headers or multi-level header requirements, you can combine `DataTablePage` or customize AntD Table column groupings in the page.

## 4. Resource API packaging suggestions (`src/api/system.ts`)

When writing a new page, the API layer is placed directly in the corresponding `src/api/*.ts` and follows the following project conventions:

1. **Start and stop are separated from ordinary editing**: Do not mix `enabled` with ordinary `PUT /:id` and submit it in full. The project standard is to have an independent `PUT /:id/enabled` (body `{ enabled }`), and the corresponding button permissions are also independent `:status` permission codes. `visible` follows the same principle as `/:id/visible` (`{ visible }`).
2. **Type Definition**: List row types inherit from or contain `id: number` and `enabled?: boolean` (`ResourceRecord` for `ResourceCrudPage` expects `id` fields by default).
3. **Use `apiGet` / `apiPost` etc. wrapper**: they will automatically unwrap the envelope and enjoy single-flight deduplication and silent refresh (see [Request layer and session synchronization](/admin/request-auth)).
4. **Cross-page drop-down interface**: If the drop-down option calls other module data, priority is given to using the `/api/system/options/...` series interfaces (their permissions are `AnyOf` multi-code sharing, and ordinary roles can also be accessed). Do not directly hard-tune interfaces that require management permissions for the target page. For example:
   - `/api/system/options/departments`
   - `/api/system/options/positions`
   - `/api/system/options/roles`
   - `/api/tenant/options/members`
