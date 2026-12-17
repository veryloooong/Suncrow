# Branding and theme presets

Suncrow uses a four-bird solar mark. Four birds form a pinwheel around a warm solar core,
inside a thin outer ring. The current treatment is **Burnished Copper Relief**: solid copper
surfaces, engraved feather grooves and a bright ember core. The mark appears on the login and
setup screens, in the sidebar and in the README.

![Suncrow mark](../web/public/logo.svg)

## Asset sources

| Path | Purpose |
| --- | --- |
| `web/public/logo.svg` | Source of truth for the mark. Edit this file first. |
| `web/public/logo.png` | 512×512 raster fallback for older renderers and README previews. |
| `web/public/logo.webp` | 512×512 WebP fallback, quality 92. |
| `web/src/app/icon.png` | Next.js app icon. Keep it byte-identical to `logo.png`. |
| `web/src/app/favicon.ico` | Browser tab icon with 16, 32, 48 and 64 px frames. |

Keep the following rules when changing the mark:

- Derive every raster from the SVG. Do not upscale an existing PNG.
- Render favicon frames directly from the SVG at each target size. Resizing the 512 px PNG
  introduces soft or coloured edges at 16 px.
- Regenerate `logo.png`, `logo.webp`, `icon.png` and `favicon.ico` together. A partial update
  leaves the login screen, sidebar, installed app and tab icon out of sync.
- Check transparent edges on a dark background before committing.

Next.js adds a content hash to the emitted icon URLs, so a new build produces a new URL. An
already-open tab can still keep the previous icon until it is reloaded or reopened. Browser
automation extensions can also overlay their own badge on the tab; that badge is extension UI,
not the Suncrow favicon.

## Theme presets

Theme presets live in `web/src/styles/presets/` and are listed in
`web/src/lib/preferences/theme.ts`. The default preference is the original neutral theme:
`theme_preset = "default"` with light mode.

| Value | Character |
| --- | --- |
| `default` | Suncrow Mono: neutral black, white and grey; the default palette. |
| `suncrow-signal` | Suncrow Signal: high-contrast red-orange accents and hard edges. |
| `suncrow-aurora` | Suncrow Aurora: dark surfaces with bright teal accents. |
| `suncrow-iris` | Suncrow Iris: soft violet accents and rounded surfaces. |
| `suncrow-cyan` | Cool cyan accent on neutral light or dark surfaces. |
| `suncrow-gold` | Warm copper and gold palette that matches the burnished mark. |
| `suncrow-dawn` | Rose and peach morning light over warm ivory surfaces. |
| `suncrow-jade` | Calm tea-green and pine tones with a cool mineral edge. |
| `suncrow-dusk` | Indigo and violet twilight with a soft periwinkle glow. |
| `suncrow-ember` | Burnt clay and ember orange over grounded stone surfaces. |
| `suncrow-citrus` | Suncrow Citrus: orange accent with a lighter, friendlier tone. |

Every preset provides both light and dark token sets. Presets only change CSS custom
properties (colours, borders, shadows and chart colours). They do not change routes, data,
permissions or component behaviour. The selected preset is stored in the client cookie and
applied before first paint by the theme boot script.

Light and dark comparison captures for all 11 presets live in `screenshots/v2/themes/`; the Themes
section of the README embeds them as a collapsible gallery. Add a matching capture when you add
a preset.

Every preset uses a `Suncrow <semantic name>` display name and the matching `value` slug
(`suncrow-aurora`, `suncrow-citrus`, `suncrow-iris`, `suncrow-signal` and so on). Theme cookies
written before the rename (`neon`, `tangerine`, `soft-pop`, `brutalist`) are mapped to the new
values by the boot script and rewritten automatically.

The Suncrow presets share `web/src/styles/suncrow-family.css`. Each preset supplies only its
colour tokens; the family layer adds the common sidebar finish, active navigation, card
surfaces, primary controls, tabs and quota bars. This keeps Cyan, Gold, Dawn, Jade, Dusk and
Ember visually related and makes future palettes a token-only change. Signal, Aurora, Iris and
Citrus keep their hard-edged, neon, rounded and light identities, but still consume the same
semantic tokens instead of forking components.

The login page adds `--login-card-radius` and `--login-card-shadow` from
`web/src/styles/login.css`. Card radius, depth and control radii are derived from the active
preset, so the zero-radius Suncrow Signal, the rounded Suncrow Iris and the copper Suncrow
Gold each get a login surface that belongs to their palette instead of sharing one hard-coded
style.

## Adding a preset

1. Create `web/src/styles/presets/<value>.css`.
2. Add the generator header:

   ```css
   /*
   label: Display Name
   value: display-name
   */
   ```

3. Define the light palette under `:root[data-theme-preset="display-name"]` and the dark
   palette under `.dark:root[data-theme-preset="display-name"]`. Add family palettes to
   `SUNCROW_FAMILY_PRESETS` in `theme.ts` to inherit the shared family finish.
4. Keep the semantic token names used by the default theme (`--background`, `--foreground`,
   `--card`, `--primary`, `--sidebar-*`, `--chart-*`, shadows and so on). Do not hard-code
   colours in components.
5. From `web/`, run `npm run generate:presets` to update the generated preset list.
6. Check the new preset in both light and dark modes, then run:

   ```bash
   npx tsc --noEmit -p tsconfig.json
   npm run build
   ```
