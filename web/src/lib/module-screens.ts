// Default empty module screen registry. Starters override this module via Vite alias
// (ADMINITY_SCREENS_ENTRY) to plug in screens compiled by tools/compose.
import type { SpecRoute } from "./compose";

export const moduleScreens: SpecRoute[] = [];
