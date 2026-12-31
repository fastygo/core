# @fastygo/ui

The design system and admin panel from [fastygo/core](https://github.com/fastygo/core), for Svelte 5 and Vite.

Install the package with `npm install @fastygo/ui svelte`.

```svelte
<script lang="ts">
  import { Button } from "@fastygo/ui";
  import Icon from "@fastygo/ui/icons";
  import "@fastygo/ui/styles.css";
</script>

<Button><Icon name="delete" /> Delete</Button>
```

The package ships Svelte and TypeScript sources. In the consumer's Vite configuration, exclude it from dependency prebundling:

```js
export default {
  optimizeDeps: { exclude: ["@fastygo/ui"] },
};
```

Set the skin with `document.documentElement.dataset.skin`: `sky`, `minimal` or `grafite`. Add the `dark` class for dark mode.

| Export | Content |
| --- | --- |
| `@fastygo/ui`, `/ui/*`, `/utils` | Svelte 5 primitives and utilities |
| `/styles.css`, `/tokens.css`, `/skins/*` | Complete panel CSS, design tokens and skins |
| `/icons`, `/icons/*` | Icon component, Iconoir SVG files and mapping |
| `/fonts/*` | IBM Plex Sans |
| `/i18n`, `/i18n/*` | English and Russian translations |
| `/prefs` | Theme, skin and density preferences |
| `/web/*` | Existing admin panel components and runtime |

To generate screens and build the complete admin panel, use [`@fastygo/compose`](https://www.npmjs.com/package/@fastygo/compose).

## License

Apache-2.0. Icons: [Iconoir](https://iconoir.com), MIT (`packages/icons/LICENSE-iconoir`). Font: IBM Plex Sans, SIL Open Font License 1.1 (`packages/fonts/LICENSE-OFL.txt`).
