/*
 * Material 3 primitives, shared by every screen: the barrel only (as in
 * claudication's web/src/ui/primitives, which these files are copied from).
 *
 * Each family lives in its own file and imports its neighbours from those
 * files directly, never from here, so nothing here can make a cycle.
 */
export { Button, ButtonLink, IconButton, IconLink, buttonClass } from './button'
export type { ButtonLook, ButtonSize, ButtonTone, ButtonVariant } from './button'
export { ChoiceCards, Segmented, SubNav } from './choice'
export { ConfirmDialog, ConfirmProvider, useConfirm, type ConfirmRequest } from './confirm'
export { Chip, Figure, Figures, InputChip, KeyValue, Overline, Stat, StatGrid } from './data'
export { Banner, Empty, ErrorBanner, ErrorState, Freshness, Loading, Muted, Verbatim } from './feedback'
export { Checkbox, Field, SearchField, Select, SettingSwitch, Switch, TextArea, outlinedField } from './field'
export type { SelectOption } from './field'
export { Help, HoverTip, InfoTip, Note, Tip } from './info'
export { AppLink, InlineLink, appLinkClass, follow, isPlainLeftClick, openRow, rowClick } from './link'
export { AddButton, ListRow, ListSummary, ListToolbar, RowBadge } from './list'
export { ErrorModal, Modal } from './modal'
export { CatalogPicker, CatalogPickerDialog, matchesQuery, type PickerItem } from './picker'
export { AppTitle, BrandMark, Breadcrumbs, NavRail, VersionTag, railItem } from './nav'
export { MenuDivider, Popover, menuItem, menuSurface, useAnchoredPanel } from './popover'
export type { Placement } from './popover'
export { EditableTitle } from './editable-title'
export { Spinner } from './spinner'
export { Table, Td, Tr, TrDetail } from './table'
export { CopyButton, copyText } from './copy'
export { Actions, Card, CardTitle, DangerZone, Page, Section, Stack, Tile, UnsavedBar, tile } from './surface'
export type { Gap } from './surface'
export type { Tone } from '../styles/tone'
export { ICON, type IconName } from './icons'
export { FitContext } from './fit'
