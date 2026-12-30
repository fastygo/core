<script lang="ts" module>
  // Icons resolved via @fastygo/core-icons mapping.json: Iconoir (MIT, see packages/icons/LICENSE-iconoir) and original fastygo icons.
  import mappingJson from "@fastygo/core-icons/mapping.json";

  type MapEntry = { iconoir?: string; source?: string; variant: string; path: string; aliases?: string[] };
  const mapping = mappingJson as Record<string, MapEntry>;

  const solidFiles = import.meta.glob("../../node_modules/@fastygo/core-icons/solid/*.svg", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
  const regularFiles = import.meta.glob("../../node_modules/@fastygo/core-icons/regular/*.svg", { query: "?raw", import: "default", eager: true }) as Record<string, string>;

  const byRelPath: Record<string, string> = {};
  function index(prefix: string, files: Record<string, string>) {
    for (const [full, svg] of Object.entries(files)) {
      const file = full.split("/").pop()!;
      byRelPath[prefix + "/" + file] = svg.replace("<svg ", '<svg class="icon-svg" aria-hidden="true" focusable="false" ');
    }
  }
  index("solid", solidFiles);
  index("regular", regularFiles);

  const aliasToKey: Record<string, string> = {};
  for (const [key, entry] of Object.entries(mapping)) {
    for (const a of entry.aliases ?? []) {
      if (!mapping[a] && !aliasToKey[a]) aliasToKey[a] = key;
    }
  }

  export const iconNames = Object.keys(mapping).sort();

  export function resolveIcon(name: string): string {
    const key = mapping[name] ? name : aliasToKey[name];
    if (key && mapping[key]) {
      const hit = byRelPath[mapping[key].path];
      if (hit) return hit;
    }
    return byRelPath["solid/" + name + ".svg"]
      ?? byRelPath["regular/" + name + ".svg"]
      ?? byRelPath["solid/database.svg"]
      ?? "";
  }
</script>

<script lang="ts">
  let { name, small = false }: { name: string; small?: boolean } = $props();
  const svg = $derived(resolveIcon(name).replace('class="icon-svg"', (small ? 'class="icon-svg sm icon-' : 'class="icon-svg icon-') + name + '"'));
</script>

{@html svg}
