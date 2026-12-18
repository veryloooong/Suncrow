# UI localization

English source text is the translation key. `t(key, vars)` is shared by React
components, module constants, toasts and non-React helpers; missing keys fall back
to English. Keep keys, `{name}` placeholders, HTML formatting tags, Go template
actions and literal command/API examples intact when adding translations.

The registered locales are English (`en`), Turkish (`tr`), French (`fr`), Brazilian
Portuguese (`pt-BR`), Simplified Chinese (`zh-CN`) and Vietnamese (`vi`). The Preferences language control renders
`LOCALES` directly. A saved
`suncrow.locale` browser preference takes priority over browser language detection;
otherwise an exact language tag, then its base language, is matched. Chinese
browser variants use the available Simplified Chinese dictionary. Static export
and unsupported languages retain the English default. Switching language saves
the preference and reloads the page, following the existing module-level design.

To add a locale, add `locales/<code>.json` and register it in `Locale`, `LOCALES`,
`DICTIONARIES` and `INTL_LOCALES` in `index.ts`. Date/number formatting uses
`intlLocale`, and the HTML `lang` attribute follows the selected locale.

Run `npm run test:i18n` and `npm run build:static` from `web/`. The dictionary
checker parses TypeScript/TSX call sites with the TypeScript compiler: it rejects
duplicate keys, checks every literal `t(...)`/`tRich(...)` key, validates
placeholders, and also checks dynamic `t(expr)` arguments when `expr` has a finite
string-literal union type (for example option lists declared with `as const` or
`satisfies`). Open-ended dynamic call sites are counted in the output and can be
listed with `node scripts/check-i18n.mjs --list-dynamic`. Runtime tests exercise
language detection, persistence, English fallback and prototype-safe lookups.

Keep translatable option labels in `as const` or `satisfies` tables so the checker
can see their literal values. Legacy helpers that bypass `t()` (such as `tx` and
`planeText` in the asset-plane views) are not covered by the checker and should
be migrated to `t()` rather than extended.

The initial Simplified Chinese dictionary reuses Chinese wording from this
repository's parent of commit `e233c02` (the English translation migration), with
additional translations for current functionality and normalized UI terminology.
This only localizes interface text; backend data, user content, model responses,
protocol identifiers and tool output are not rewritten.

The Vietnamese dictionary was translated from the English source keys by a
native Vietnamese speaker, with terminology normalized to the terms Vietnamese
security practitioners use. It has the same interface-only scope.
