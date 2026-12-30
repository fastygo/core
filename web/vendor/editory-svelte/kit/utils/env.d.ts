/**
 * Dev-only warnings switch, bundle-agnostic (no ESM-only meta property, so the utils work in ESM, CJS, IIFE / classic
 * script bundles, e.g. the web components). On when `globalThis.__UI8KIT_DEV__ === true`, or when a bundler
 * defines `process.env.NODE_ENV` as "development".
 */
export declare function isDevEnv(): boolean;
