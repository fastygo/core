# @fastygo/compose

The schema-first generator from [fastygo/core](https://github.com/fastygo/core). It compiles screen specifications into Svelte 5 and builds the admin panel from [@fastygo/ui](https://www.npmjs.com/package/@fastygo/ui).

```sh
npm install --save-dev @fastygo/compose @fastygo/ui svelte
```

```sh
# Generate an application's module screens
npx fastygo-compose screens --manifest design/modules/<module>/manifest.json \
  --out web/generated/<module> --contract contract.json [--check]

# Generate screens and build the complete admin panel
npx fastygo-compose build --out dist --manifest design/modules/<module>/manifest.json --contract contract.json

# Check or test the panel instead of building it
npx fastygo-compose build --mode check
npx fastygo-compose build --mode test
```

The CLI runs under Bun and Node.js 20 or later. The contract is the JSON produced by `panel.ContractJSON(ctx)` in fastygo/core.

## Library

```js
import { compileManifestScreens, validateSpecs } from "@fastygo/compose";

compileManifestScreens("design/modules/example/manifest.json", "web/generated/example");
```

JSON Schemas and the shared specifications are available under `@fastygo/compose/specs/*`, for example `@fastygo/compose/specs/schema/screen.schema.json`. The specification validator is `@fastygo/compose/validator`, and its command-line entry is `node_modules/@fastygo/compose/packages/specs/validator/specs-check.js`.

## License

Apache-2.0.
