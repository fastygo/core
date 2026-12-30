# Adminity icon mapping

Status: approved.

Adminity uses [Iconoir](https://github.com/iconoir-icons/iconoir) **7.12.2** (commit `39834e3f193bc0cca2c36bebb6a650471977433d`), licensed under **MIT**, Copyright (c) 2021 Luca Burgio. The license is included in [packages/icons/LICENSE-iconoir](../packages/icons/LICENSE-iconoir).

Use Iconoir solid by default. Where Iconoir has no good solid equivalent, use the corresponding **Iconoir regular** icon from the same family. The shared UI8Kit contract's Lucide convention does not apply to Adminity.

The 147 Tungsten icons map to 73 solid icons and 74 regular icons. One additional core icon, `drag-handle`, is an original fastygo icon, not an Iconoir icon. Source: Tungsten commit `bffb5eb`, which uses Lucide. Tungsten brand logos and chart artwork are not part of this mapping.

Files and their lookup data are in [packages/icons/mapping.json](../packages/icons/mapping.json). Each Iconoir SVG is 24x24 with `viewBox="0 0 24 24"`. The original fastygo `drag-handle` has `viewBox="0 0 16 16"` and is displayed at the same size. Every icon draws with `currentColor`.

## Icons

| Adminity semantic name | Tungsten Lucide name | Iconoir name | Variant |
| --- | --- | --- | --- |
| `account` | `UserRound` | `user` | regular |
| `activity` | `Activity` | `activity` | regular |
| `add` | `Plus` | `plus-circle` | solid |
| `arrow-down-right` | `ArrowDownRight` | `arrow-down-right-circle` | solid |
| `arrow-right` | `ArrowRight` | `arrow-right-circle` | solid |
| `arrow-up-right` | `ArrowUpRight` | `arrow-up-right-circle` | solid |
| `award` | `Award` | `medal` | solid |
| `banknote` | `Banknote` | `cash` | solid |
| `bed-double` | `BedDouble` | `bed` | regular |
| `bell` | `Bell` | `bell-notification` | solid |
| `bold` | `Bold` | `bold-square` | solid |
| `book-open` | `BookOpen` | `book` | solid |
| `bookmark` | `Bookmark` | `bookmark` | solid |
| `bookmark-plus` | `BookmarkPlus` | `bookmark` | regular |
| `box` | `Box` | `box-iso` | regular |
| `briefcase` | `Briefcase` | `suitcase` | regular |
| `bug` | `Bug` | `bug` | solid |
| `building` | `Building2` | `building` | regular |
| `calendar` | `Calendar` | `calendar-check` | solid |
| `calendar-check` | `CalendarCheck` | `calendar-check` | solid |
| `calendar-days` | `CalendarDays` | `calendar-check` | solid |
| `camera` | `Camera` | `camera` | solid |
| `car` | `Car` | `car` | regular |
| `chart-column` | `ChartColumn` | `reports` | solid |
| `chart-pie` | `ChartPie` | `stats-report` | regular |
| `check` | `Check` | `check-circle` | solid |
| `chevron-down` | `ChevronDown` | `nav-arrow-down` | solid |
| `chevron-left` | `ChevronLeft` | `nav-arrow-left` | solid |
| `chevron-right` | `ChevronRight` | `nav-arrow-right` | solid |
| `circle` | `Circle` | `circle` | regular |
| `clipboard-list` | `ClipboardList` | `clipboard-check` | regular |
| `clock` | `Clock` | `clock` | solid |
| `close` | `X` | `xmark-circle` | solid |
| `cloud` | `Cloud` | `cloud-square` | solid |
| `code` | `Code` | `code-brackets` | regular |
| `coffee` | `Coffee` | `coffee-cup` | regular |
| `columns` | `Columns3` | `view-columns-3` | regular |
| `copy` | `Copy` | `copy` | regular |
| `corner-down-left` | `CornerDownLeft` | `corner-bottom-left` | regular |
| `credit-card` | `CreditCard` | `credit-card` | solid |
| `dashboard` | `LayoutDashboard` | `dashboard` | regular |
| `database` | `Database` | `database` | solid |
| `delete` | `Trash2` | `trash` | solid |
| `door-open` | `DoorOpen` | `home-simple-door` | regular |
| `dot` | `Dot` | `circle` | regular |
| `download` | `Download` | `download-circle` | solid |
| `drag-handle` | — | — (original fastygo) | solid |
| `dumbbell` | `Dumbbell` | `gym` | regular |
| `edit` | `Pencil` | `design-nib` | solid |
| `error` | `CircleAlert` | `warning-circle` | solid |
| `external-link` | `ExternalLink` | `arrow-up-right-square` | solid |
| `file-text` | `FileText` | `page` | regular |
| `file-up` | `FileUp` | `upload-square` | solid |
| `flag` | `Flag` | `white-flag` | solid |
| `folder` | `Folder` | `folder` | regular |
| `gauge` | `Gauge` | `dashboard-speed` | regular |
| `gift` | `Gift` | `gift` | regular |
| `globe` | `Globe` | `planet` | solid |
| `graduation-cap` | `GraduationCap` | `graduation-cap` | solid |
| `hammer` | `Hammer` | `hammer` | regular |
| `heading` | `Heading2` | `h-square` | regular |
| `headphones` | `Headphones` | `headset` | solid |
| `heart` | `Heart` | `heart` | solid |
| `help` | `CircleQuestionMark` | `help-circle` | solid |
| `hide` | `EyeOff` | `eye-closed` | regular |
| `history` | `History` | `clock-rotate-right` | regular |
| `home` | `House` | `home` | regular |
| `hotel` | `Hotel` | `building` | regular |
| `image` | `Image` | `media-image` | regular |
| `image-plus` | `ImagePlus` | `media-image-plus` | regular |
| `image-thumbnail` | `ImageIcon` | `media-image` | regular |
| `image-up` | `ImageUp` | `upload` | regular |
| `inbox` | `Inbox` | `archive` | regular |
| `info` | `Info` | `info-circle` | solid |
| `italic` | `Italic` | `italic-square` | solid |
| `key` | `Key` | `key` | regular |
| `key-round` | `KeyRound` | `key` | regular |
| `keyboard` | `Keyboard` | `type` | regular |
| `landmark` | `Landmark` | `bank` | regular |
| `languages` | `Languages` | `chat-bubble-translate` | solid |
| `layers` | `Layers` | `multiple-pages` | regular |
| `layout-grid` | `LayoutGrid` | `dots-grid-3x3` | solid |
| `leaf` | `Leaf` | `leaf` | regular |
| `life-buoy` | `LifeBuoy` | `help-circle` | solid |
| `link` | `Link2` | `link` | regular |
| `list` | `List` | `list` | regular |
| `list-checks` | `ListChecks` | `check-square` | solid |
| `list-ordered` | `ListOrdered` | `list` | regular |
| `loading` | `LoaderCircle` | `refresh-circle` | solid |
| `lock` | `Lock` | `lock` | regular |
| `logout` | `LogOut` | `log-out` | regular |
| `mail` | `Mail` | `mail` | solid |
| `mail-check` | `MailCheck` | `mail` | regular |
| `map` | `Map` | `compass` | solid |
| `map-pin` | `MapPin` | `pin` | solid |
| `mark-all-read` | `CheckCheck` | `double-check` | regular |
| `megaphone` | `Megaphone` | `megaphone` | regular |
| `message-circle` | `MessageCircle` | `chat-bubble` | solid |
| `message-square` | `MessageSquare` | `message` | solid |
| `monitor` | `Monitor` | `hd-display` | solid |
| `moon` | `Moon` | `half-moon` | regular |
| `more` | `Ellipsis` | `more-horiz` | regular |
| `newspaper` | `Newspaper` | `post` | solid |
| `package` | `Package` | `box` | regular |
| `palette` | `Palette` | `fill-color` | solid |
| `percent` | `Percent` | `percentage-circle` | solid |
| `phone` | `Phone` | `phone` | solid |
| `plane` | `Plane` | `airplane` | regular |
| `puzzle` | `Puzzle` | `puzzle` | regular |
| `quote` | `Quote` | `quote` | solid |
| `receipt` | `Receipt` | `printing-page` | regular |
| `remove` | `Minus` | `minus-circle` | solid |
| `remove-formatting` | `RemoveFormatting` | `erase` | solid |
| `search` | `Search` | `search` | regular |
| `server` | `Server` | `server` | solid |
| `settings` | `Settings` | `settings` | regular |
| `share2` | `Share2` | `share-android` | solid |
| `shield` | `Shield` | `shield` | regular |
| `shield-check` | `ShieldCheck` | `shield-check` | regular |
| `shield-off` | `ShieldOff` | `shield-xmark` | regular |
| `ship` | `Ship` | `sea-waves` | regular |
| `shopping-bag` | `ShoppingBag` | `shopping-bag` | regular |
| `shopping-cart` | `ShoppingCart` | `cart` | regular |
| `sort` | `ChevronsUpDown` | `sort` | regular |
| `sort-ascending` | `ArrowUp` | `arrow-up-circle` | solid |
| `sort-descending` | `ArrowDown` | `arrow-down-circle` | solid |
| `sparkles` | `Sparkles` | `sparks` | solid |
| `star` | `Star` | `star` | solid |
| `stethoscope` | `Stethoscope` | `hospital-circle` | solid |
| `store` | `Store` | `shop` | regular |
| `success` | `CircleCheck` | `check-circle` | solid |
| `sun` | `Sun` | `sun-light` | regular |
| `tag` | `Tag` | `label` | solid |
| `tags` | `Tags` | `label` | solid |
| `terminal` | `Terminal` | `terminal` | regular |
| `ticket` | `Ticket` | `label` | regular |
| `trending-up` | `TrendingUp` | `stats-up-square` | solid |
| `truck` | `Truck` | `delivery-truck` | regular |
| `upload` | `Upload` | `upload-square` | solid |
| `user` | `User` | `user` | regular |
| `users` | `Users` | `group` | regular |
| `utensils` | `Utensils` | `cutlery` | regular |
| `video` | `Video` | `facetime` | solid |
| `view` | `Eye` | `eye` | solid |
| `wallet` | `Wallet` | `wallet` | solid |
| `warehouse` | `Warehouse` | `garage` | regular |
| `warning` | `TriangleAlert` | `warning-triangle` | solid |
| `wrench` | `Wrench` | `wrench` | regular |

## Tungsten menu names and aliases

Preserve these metadata names for compatibility with Tungsten resource, page and action definitions.

| Tungsten menu name | Adminity semantic name | Iconoir name | Variant |
| --- | --- | --- | --- |
| `activity` | `activity` | `activity` | regular |
| `award` | `award` | `medal` | solid |
| `banknote` | `banknote` | `cash` | solid |
| `bar-chart` | `chart-column` | `reports` | solid |
| `bed` | `bed-double` | `bed` | regular |
| `bed-double` | `bed-double` | `bed` | regular |
| `bell` | `bell` | `bell-notification` | solid |
| `book` | `book-open` | `book` | solid |
| `book-open` | `book-open` | `book` | solid |
| `bookmark` | `bookmark` | `bookmark` | solid |
| `box` | `box` | `box-iso` | regular |
| `briefcase` | `briefcase` | `suitcase` | regular |
| `bug` | `bug` | `bug` | solid |
| `building` | `building` | `building` | regular |
| `building-2` | `building` | `building` | regular |
| `calendar` | `calendar` | `calendar-check` | solid |
| `calendar-check` | `calendar-check` | `calendar-check` | solid |
| `calendar-days` | `calendar-days` | `calendar-check` | solid |
| `camera` | `camera` | `camera` | solid |
| `campaign` | `megaphone` | `megaphone` | regular |
| `car` | `car` | `car` | regular |
| `chart` | `chart-column` | `reports` | solid |
| `chart-column` | `chart-column` | `reports` | solid |
| `chart-pie` | `chart-pie` | `stats-report` | regular |
| `clipboard` | `clipboard-list` | `clipboard-check` | regular |
| `clock` | `clock` | `clock` | solid |
| `cloud` | `cloud` | `cloud-square` | solid |
| `code` | `code` | `code-brackets` | regular |
| `coffee` | `coffee` | `coffee-cup` | regular |
| `coupon` | `ticket` | `label` | regular |
| `credit-card` | `credit-card` | `credit-card` | solid |
| `database` | `database` | `database` | solid |
| `discount` | `percent` | `percentage-circle` | solid |
| `door` | `door-open` | `home-simple-door` | regular |
| `door-open` | `door-open` | `home-simple-door` | regular |
| `dumbbell` | `dumbbell` | `gym` | regular |
| `file` | `file-text` | `page` | regular |
| `file-text` | `file-text` | `page` | regular |
| `flag` | `flag` | `white-flag` | solid |
| `folder` | `folder` | `folder` | regular |
| `gauge` | `gauge` | `dashboard-speed` | regular |
| `gift` | `gift` | `gift` | regular |
| `globe` | `globe` | `planet` | solid |
| `graduation-cap` | `graduation-cap` | `graduation-cap` | solid |
| `grid` | `layout-grid` | `dots-grid-3x3` | solid |
| `hammer` | `hammer` | `hammer` | regular |
| `headphones` | `headphones` | `headset` | solid |
| `heart` | `heart` | `heart` | solid |
| `home` | `home` | `home` | regular |
| `hotel` | `hotel` | `building` | regular |
| `house` | `home` | `home` | regular |
| `image` | `image` | `media-image` | regular |
| `inbox` | `inbox` | `archive` | regular |
| `invoice` | `file-text` | `page` | regular |
| `key` | `key` | `key` | regular |
| `landmark` | `landmark` | `bank` | regular |
| `layers` | `layers` | `multiple-pages` | regular |
| `layout-grid` | `layout-grid` | `dots-grid-3x3` | solid |
| `leaf` | `leaf` | `leaf` | regular |
| `life-buoy` | `life-buoy` | `help-circle` | solid |
| `list` | `list` | `list` | regular |
| `list-checks` | `list-checks` | `check-square` | solid |
| `lock` | `lock` | `lock` | regular |
| `mail` | `mail` | `mail` | solid |
| `map` | `map` | `compass` | solid |
| `map-pin` | `map-pin` | `pin` | solid |
| `megaphone` | `megaphone` | `megaphone` | regular |
| `message` | `message-square` | `message` | solid |
| `message-circle` | `message-circle` | `chat-bubble` | solid |
| `message-square` | `message-square` | `message` | solid |
| `money` | `banknote` | `cash` | solid |
| `news` | `newspaper` | `post` | solid |
| `newspaper` | `newspaper` | `post` | solid |
| `order` | `receipt` | `printing-page` | regular |
| `package` | `package` | `box` | regular |
| `palette` | `palette` | `fill-color` | solid |
| `percent` | `percent` | `percentage-circle` | solid |
| `phone` | `phone` | `phone` | solid |
| `pie-chart` | `chart-pie` | `stats-report` | regular |
| `plane` | `plane` | `airplane` | regular |
| `plugin` | `puzzle` | `puzzle` | regular |
| `puzzle` | `puzzle` | `puzzle` | regular |
| `receipt` | `receipt` | `printing-page` | regular |
| `report` | `clipboard-list` | `clipboard-check` | regular |
| `restaurant` | `utensils` | `cutlery` | regular |
| `school` | `graduation-cap` | `graduation-cap` | solid |
| `server` | `server` | `server` | solid |
| `settings` | `settings` | `settings` | regular |
| `shield` | `shield` | `shield` | regular |
| `ship` | `ship` | `sea-waves` | regular |
| `shipping` | `truck` | `delivery-truck` | regular |
| `shop` | `store` | `shop` | regular |
| `shopping-bag` | `shopping-bag` | `shopping-bag` | regular |
| `shopping-cart` | `shopping-cart` | `cart` | regular |
| `sparkles` | `sparkles` | `sparks` | solid |
| `star` | `star` | `star` | solid |
| `stethoscope` | `stethoscope` | `hospital-circle` | solid |
| `store` | `store` | `shop` | regular |
| `support` | `life-buoy` | `help-circle` | solid |
| `tag` | `tag` | `label` | solid |
| `tags` | `tags` | `label` | solid |
| `tasks` | `list-checks` | `check-square` | solid |
| `terminal` | `terminal` | `terminal` | regular |
| `ticket` | `ticket` | `label` | regular |
| `tool` | `wrench` | `wrench` | regular |
| `trending-up` | `trending-up` | `stats-up-square` | solid |
| `truck` | `truck` | `delivery-truck` | regular |
| `user` | `user` | `user` | regular |
| `users` | `users` | `group` | regular |
| `utensils` | `utensils` | `cutlery` | regular |
| `video` | `video` | `facetime` | solid |
| `wallet` | `wallet` | `wallet` | solid |
| `warehouse` | `warehouse` | `garage` | regular |
| `wrench` | `wrench` | `wrench` | regular |
| Unknown menu name | `circle` | `circle` | regular |

## Rendering

- Render through the UI8Kit Icon primitive. Standard display sizes are 16px and 24px.
- Decorative icons are hidden with `aria-hidden="true"`. Icon-only buttons need an accessible label.
- Mirror directional icons in right-to-left layouts.
- Some SVGs define clipping paths or masks. If the same icon is inlined more than once and an earlier copy is hidden, give the inlined definitions unique IDs.
