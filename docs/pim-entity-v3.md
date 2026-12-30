# PIM feasibility on Entity v3

Status: feasibility note for epic fastygo/adminity#2 ("Check feasibility of PIM").
Scope: can the current Entity v3 model (`fastygo/server/pkg/entity`) express product variants and attribute sets?

## What Entity v3 offers today

From `pkg/entity/entity.go` (server module pinned by core):

- A model is a list of collections; a collection is a list of fields.
- Field keys: `name`, `type`, `required`, `pii`, `values` / `options` (enum).
- Field types: `string`, `text`, `integer`, `number`, `boolean`, `date`, `datetime`, `timestamp`, `email`, `url`, `enum`, `json`, `relation`, `ulid`, `decimal`, `money`, `belongsTo`, `manyToMany`.
- Record validation checks required fields, rejects unknown fields, and checks enum values and scalar types.
- There is no `unique` flag, no composite key, no per-field target collection, and no conditional or schema-driven field set.

In core, `schema/schema.go` derives relation targets from the field name (`productId` -> `products`), and `panel/taxonomy.go` treats `parent` / `parentId` (or a self-referencing relation) as a tree, rejecting cycles.

## Product variants

Feasible as data, with conventions:

| Need | Entity v3 today | Gap |
|---|---|---|
| Product -> variants | `variants` collection with `belongsTo` field `productId` | none for storage; target is inferred from the name |
| Variant axes (size, color) | `enum` fields on `variants`, or a `json` field | enum values are fixed in the schema, so axes cannot differ per product family without a schema change |
| Unique SKU | `string` + `required` | no uniqueness constraint; duplicates are accepted |
| Unique axis combination per product | none | not enforceable |
| Variant inherits product attributes | none | application code must merge |
| Variant media | `belongsTo`/`manyToMany` to `media` | none for storage |

## Attribute sets

Partly feasible:

- An attribute set can be a collection (`attribute_sets`), attributes a collection (`attributes`) with `setId` `belongsTo`, and products can reference a set with `attributeSetId`.
- Attribute values per product can live in a `json` field (`attributes`) or in an EAV collection (`product_attribute_values` with `productId`, `attributeId`, `value`).
- `json` values are not validated against the attribute definitions: type, required and enum constraints of an attribute are not enforced on the stored value.
- With EAV, each value is a string-like field, so typed attributes (number, boolean, date) lose type checks, and one value per attribute per product is not enforced.
- Localized attribute values (en/ru) have no representation other than extra keys inside `json`.

## Conclusion

Entity v3 can store a PIM catalog (products, variants, attribute sets, categories as a taxonomy tree) using collections, `belongsTo`/`manyToMany` and `json`. It cannot enforce the rules that make a PIM reliable: uniqueness, typed dynamic attributes, and per-set attribute requirements. A PIM built now would need those checks in application code.

## Required changes (proposed, not implemented)

1. `unique: true` on a field, and optionally `uniqueWith: ["productId"]` for composite uniqueness (SKU; axis combination per product).
2. Explicit relation target (`target: "<collection>"`) instead of guessing from the field name, so `parentId`-style and renamed relations resolve reliably.
3. A typed dynamic-attribute mechanism: either validate a `json` field against an attribute-set record (type, required, enum values, locale), or a first-class `attributes` field type with the same rules.
4. Optional variant axes declared on the product family (a `manyToMany` to `attributes`), so axes are data rather than schema enums.

Items 1 and 2 are small, backward-compatible additions to Entity v3. Items 3 and 4 are design decisions for the Entity owner and should be settled before a PIM module is built.
