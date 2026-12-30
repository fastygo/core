# Adminity specifications

Runtime-independent descriptions of Adminity screens. This is the specification skeleton from
[ADR-0008](../../docs/adr/ADR-0008-spec-driven-screens.md); the generator for Svelte, Go `html/template`, React, Vue
and other runtimes is the next step. The current Svelte screens do not consume these files yet.

## Ownership and files

| Path | Content | Owner |
| --- | --- | --- |
| `design/tokens.json` | Semantic tokens mapped to `packages/tokens/skins/` | Figma Designer |
| `design/density.json` | `comfortable` and `compact` sizes and spacing | Figma Designer |
| `design/typography.json` | Text styles and mobile text styles | Figma Designer |
| `design/components/<name>.json` | Component parts, variants, sizes and states | Figma Designer |
| `design/modules/<module>/<name>.json` | Design specs for components used only by one module | Figma Designer |
| `components/<name>.json` | Reusable compositions of UI8Kit primitives | Engineering |
| `fields.json` | Entity v3 types and formats to controls, cells and filters | Engineering |
| `layouts/<name>.json` | Shared layouts with named slots | Engineering, with Figma Designer for visuals |
| `screens/<name>.json` | Screens, data sources and actions | Engineering, with Figma Designer for visuals |
| `resources/<name>.json` | Presentation overrides for one `dataset/collection` | Engineering |
| `i18n/en.json`, `i18n/ru.json` | Flat translation dictionaries with identical keys | Engineering |
| `icons.json` | Semantic icon names mapped to files in `packages/icons/` | Engineering, with Figma Designer |
| `fixtures/<name>.json` | Sample data for rendering screens, layouts or components | Engineering |
| `spec.schema.json`, `schema/` | JSON Schema draft 2020-12 contracts | Engineering, coordinated with Figma Designer for visual changes |

Shared component specs live in `packages/specs/design/components/`; module-only ones live in
`packages/specs/design/modules/<name>/`, where `<name>` is the module name. Both use the same design-component schema.
File names and component names are unique across these locations.

Figma Designer owns everything under `design/`. If the designer needs a new visual property, change the schemas together
with the engineering owner. The files committed now are minimal starting examples.

Run:

```sh
bun run specs:check
bun run specs:test
```

## Documents

Every document except the flat i18n dictionaries has `specVersion: 1` and a `kind`. The validator chooses the schema by
file path from `x-files` in `spec.schema.json`. Objects are closed: unknown properties fail validation.

## Values and grid

Visual values are token references `{"$token": "color.primary"}` or non-negative integers in logical pixels.
Structural choices such as `display`, `align` and `direction` use enumerated words. There is no CSS, no selectors,
no `class` and no `style`.

- Dimensions, margins, gaps and layout padding are multiples of **8**. Zero is allowed.
- **Inner padding of controls** may use 4px steps (4, 8, 12, 16, ...). Controls may also use a **gap of 4px**. Set `"control": true` on a design component to
  enable this for its padding. `design/density.json` applies the same exception only to `controlPadding`.
- Borders and indicators are non-negative integer pixel thicknesses outside the spacing grid; focus rings and their offset are 0 or 2px. Corners use the radius tokens or 0, 4, 8, 12, 16.
- Font sizes, line heights and font weights describe typography and are separate from the spacing grid.
- The preferred form for repeated values is a token.

## Design tokens

`design/tokens.json` declares each semantic token with a type: `color`, `font`, `radius`, `shadow`, `spacing` or
`dimension`. Its value is `{"$skin": "--primary"}`, an alias to another token, or, for spacing and dimensions, an integer.
Every `$skin` source must resolve in Sky, Minimal and Grafite, in both light and dark mode. Dark mode inherits values that
only the light mode of the same skin declares. Optional `overrides.<skin>.<light|dark>` selects another skin source.

`design/density.json` automatically exposes `density.<property>`, resolved for the active density. Both densities must
declare the same properties. `design/typography.json` exposes `typography.<style>` and, for mobile styles,
`typography.mobile.<style>`.

## Design components

Each component names a UI8Kit `primitive` and required `parts.root`; additional named parts are optional. A part has
`base`, responsive overrides (`sm`, `md`, `lg`, `xl`, `2xl`), `density.comfortable`, `density.compact` and `states`.
The root must declare both densities. States are `default`, `hover`, `focus-visible`, `active`, `disabled`, `error`,
`loading` and `selected`. `variants` and `sizes` override these same part structures by part name.

```json
{
  "specVersion": 1,
  "kind": "design-component",
  "name": "Badge",
  "primitive": "Text",
  "control": true,
  "parts": {
    "root": {
      "base": {
        "background": { "$token": "color.accent" },
        "foreground": { "$token": "color.accent-foreground" },
        "radius": { "$token": "radius.default" }
      },
      "density": {
        "comfortable": { "padding": { "block": 4, "inline": 8 } },
        "compact": { "padding": { "block": 0, "inline": 8 } }
      },
      "states": { "selected": { "borderWidth": 1, "borderColor": { "$token": "color.ring" } } }
    }
  }
}
```

## Overlays, text and pointer media

- `offset` is the distance between a floating overlay (dropdown, menu, popover, tooltip) and its trigger. It accepts 0, 4,
  multiples of 8, or a spacing or dimension token that resolves to one of those values. Ordinary margins still use the 8px grid.
- `truncate: { "ellipsis": true, "lines": 2 }` limits text to the given number of lines. With `ellipsis: false`, overflowing
  text is clipped without an ellipsis.
- `minWidth: "trigger"` makes a part at least as wide as the element that opened it, for example a menu and its trigger.
- A design part's `media.coarse` and `media.fine` override styles for coarse (touch) and fine pointer devices, matching
  `(pointer: coarse)` and `(pointer: fine)`. Precedence, from lowest to highest: base, responsive, density, media, states.
  Coarse-pointer touch targets must still be at least 48px; only the fine-pointer override may use a smaller value,
  consistent with desktop breakpoint overrides.
- View conditions accept `{ "media": { "pointer": "coarse" } }` or `"fine"`, including inside `all`, `any` and `not`.

## Keyboard, accessibility and data binding

Design components, design parts and view elements accept `keyboard`, `aria` and `bind`. A component-level value applies to
its root part. A part-level value replaces the corresponding component-level property for that part; variant and size
part values override the base part. A view element's value replaces the corresponding property of the rendered component.
Every runtime must apply the same precedence.

- `keyboard` maps keys to one action or an ordered list of actions. Keys use DOM key names such as `Enter`, `Escape`,
  `ArrowDown`, `Home`, `Space`, `A`, with optional modifiers `Ctrl`, `Shift`, `Alt`, `Meta` and `Mod` (Command on Apple platforms,
  Control elsewhere), joined by `+`.
  - A string in a design component is a built-in component command; a string in a view refers to a screen action or a
    composed component's event.
  - `{ "component": "focus-next", "target": "content", "focus": "root" }` runs a built-in component command. Commands are
    `open`, `close`, `toggle`, `activate`, `select`, `clear`, `focus-next`, `focus-previous`, `focus-first`, `focus-last`,
    `focus`, `increment`, `decrement` and `submit`. `target` and `focus` name parts of the same component.
  - `{ "action": "save", "params": { "id": { "$": "record.id" } } }` runs a named action. In a design component, that name
    must be declared by one of the component's `bind.actions`.
  - Both object forms accept `preventDefault`, `stopPropagation` (both default to false) and a `when` condition.
- `aria` has a WAI-ARIA `role`, `attributes` and `live`. Attributes use their full ARIA names. Accessible text is a translation
  or a data binding. States accept typed constants or `{ "$": "path" }`. Element references use `{ "parts": ["label"] }`
  or a data binding. `live` is `{ "politeness": "off" | "polite" | "assertive", "atomic": true, "relevant": ["additions", "text"] }`.
- `bind` maps component properties to data:
  - `{ "source": "list", "field": "records", "mode": "read" }` reads a field of a named screen data source. In a design
    component, `source` names the expected input; a view element overrides this binding with a concrete one.
  - `{ "operation": "listRecords", "field": "records", "mode": "read", "params": {} }` binds directly to an API operation.
  - `{ "$": "form.name", "mode": "two-way" }` binds a data path.
  - `mode` is required: `read`, `write` or `two-way`.
  - `actions` maps component events to `{ "action": "name", "params": {} }`. In a design component these declare the events
    it emits; a screen element binds the same event names to its screen actions.

## Extended component properties

These properties are available in `design/components/<name>.json`:

- `gap: 4` is allowed when the component has `"control": true`, directly or through a spacing token.
- `borderWidth` and `indicator.thickness` are non-negative integer logical pixels and are exempt from the spacing grid.
  An indicator is `{ "thickness": 2, "position": "bottom", "color": { "$token": "color.primary" } }`;
  positions are `top`, `bottom`, `start` and `end`.
- `touchTargetHeight` is at least 48px on mobile: in `design/density.json` and in a component's base, density and states.
  Responsive overrides from `sm` upward may use a smaller value on the grid.
- Each part's `density.comfortable` and `density.compact` may declare custom size properties in camelCase,
  such as `"trackWidth": 40`. `design/density.json` also accepts custom sizes, declared in both densities and exposed as
  `density.<name>`. Custom sizes are integers or token references and follow the 8px grid.
- `icon` on a part or in its styles is `{ "name": "search", "position": "start" }`. The name must exist in
  `icons.json` or as `packages/icons/solid/<name>.svg` or `packages/icons/regular/<name>.svg`;
  `position` is `start` or `end`.
- `noJs` on a component or part describes its html/template behavior without JavaScript:

```json
{
  "interactive": true,
  "noJs": {
    "element": "dialog",
    "serverParam": "menu",
    "fallback": { "behavior": "server-render" }
  }
}
```

`element` is `dialog`, `details`, `select`, `link`, `form`, `textarea` or `checkbox`. `redirect` is the local URL after a successful form POST (HTTP 303), for example `/r/sales/contacts?saved=1`, or a data binding. It is allowed on `form`, `textarea` and `checkbox`. External URLs are rejected; runtimes must reject bound values that do not resolve to a local path. `serverParam` is an optional query or form parameter name,
or a list of names. `fallback` is either `{ "screen": "<screen id>" }` or `{ "behavior": "..." }`, where behavior is
`native`, `submit`, `navigate`, `server-render`, `textarea` or `accessible-text`.
Set `"interactive": true` to require the component to declare `noJs`; the field remains optional for existing files.

Every skin reference in `design/tokens.json`, including overrides, must have the same category as the declaring token:
color, font, radius, shadow, or spacing/dimension. For example, a `shadow` token must reference a `--shadow*` variable.

## Screens, layouts and components

A view is a tree of nodes:

| Node | Form |
| --- | --- |
| Element | `{"use": "Button", "variant": "primary", "text": {"t": "list.new"}, "icon": {"start": "add"}, "on": {"click": "create"}, "visible": {"permission": "create"}, "children": []}` |
| Condition | `{"when": {"exists": {"$": "record"}}, "then": {...}, "else": {...}}` |
| Loop | `{"each": {"$": "list.records"}, "as": "row", "key": {"$": "row.id"}, "do": {...}}` |
| Slot | `{"slot": "content", "fallback": []}` |

`use` is a UI8Kit primitive, a composition from `components/`, or a design component. `design` optionally selects a
different file from `design/components/` by file name. `label` is the accessible name. `icon` is a name from
`icons.json`, a binding, or `{"start": ..., "end": ...}`. Visible and accessible text is always a translation key
`{"t": "key"}` or a data binding `{"$": "path"}`. Screen events refer to the screen's `actions`. A layout or component
fills named slots through the `slots` property of the element that uses it.

## Validation

`scripts/specs-check.ts` checks schemas and references without additional dependencies. It also verifies the grid, skin
tokens, English/Russian key and placeholder parity, icons, component names, layouts, slots and actions.
Changing the format means changing the schemas, this guide and the validator tests together.
