# Orbit design system

Orbit is the Growth team's internal platform at KTH AI Society (the `orbit` repository). This is
how it looks and how to extend it. Tokens live in `frontend/src/index.css`; components in
`frontend/src/components/`.

## Identity

- **Name:** Orbit, with "KTH AI Society" set in regular weight under the bold wordmark.
- **Logo:** a thin, open orbital ring sweeping around the "O" of the wordmark, with a satellite dot at its
  upper right. The source is `docs/design/Orbit_logo.svg` (PNG renders beside it); `OrbitLogo.tsx`
  reuses its exact geometry. There are three forms, all SVG in `currentColor` and always ivory on a dark
  surface:
  - `OrbitLockup`: ring, "Orbit" and "KTH AI Society". Used in the sidebar.
  - `OrbitWordmark`: ring and "Orbit" on one line, with "KTH AI Society" as text beside it. Used in the
    mobile bar.
  - `OrbitMark`: the ring around a drawn "O", with heavier strokes. Used in the favicon.

  The wordmark is live text in the system font, so no font files are needed. Its shapes follow the
  reference closely but not exactly (the reference uses Inter). Don't recolour, outline, close the ring or
  animate it.
- **Character:** professional, calm, understated. No glows, gradients, decorative illustrations or
  oversized rounding. Hierarchy comes from type size, weight and spacing, not effects.
- **Voice:** plain English for non-technical readers. Say "members who joined before the current
  registration form", not `Profile: Missing registration data`. Implementation terms belong only in
  diagnostics.

## Colour

The approved palette is defined once, as CSS variables under `:root` in `index.css`, and mapped to Tailwind
colour names with `@theme inline`. Tailwind's default palette is switched off (`--color-*: initial`), so
`bg-neutral-100`, `text-indigo-500` and similar classes don't exist. **Never write hex values in
components**; for SVG attributes, use the CSS variable (`var(--bar-track)`).

| Token (`:root`) | Value | Tailwind | Use |
|---|---|---|---|
| `--bg-main` | `#4C72A2` | `canvas` | Page background: Orbit's identity colour |
| `--bg-main-light` | `#4F76A7` | `canvas-light` | Subtle variation on the canvas only; never a gradient |
| `--bg-sidebar` | `#101825` | `sidebar` | Sidebar, mobile top bar, dark text on ivory |
| `--bg-card` | `#151F2D` | `card` | Every card and panel |
| `--nav-active` | `#30425B` | `nav-active` | Current navigation item, hover on dark surfaces |
| `--icon-bg` | `#425165` | `icon` | Icon circles, subtle borders on dark surfaces |
| `--filter-bg` | `#2C425C` | `filter` | Compact controls (date range) on the canvas |
| `--accent-ivory` | `#F8F1E1` | `ivory` | Bars, primary buttons, focus ring, the logo |
| `--bar-track` | `#37485B` | `track` | Chart tracks, "not recorded" segments |
| `--chart-blue` | `#4E73A2` | `chart-blue` | Third donut segment |
| `--chart-blue-secondary` | `#718EAE` | `chart-blue-secondary` | Second donut segment |
| `--chart-blue-light` | `#A9BED5` | `chart-blue-light`, `muted` | First donut segment; tertiary text on dark surfaces |
| `--text-heading` | `#F7F1E5` | `heading` | Headings and key numbers |
| `--text-secondary` | `#E1E5EC` | `secondary` | Body text on dark surfaces |
| `--text-primary` | `#FFFFFF` | `primary` | Body text on the blue canvas |

There's no red or amber. Warnings and errors use an ivory accent (a left border or icon) on a card, plus
an icon and wording. Status is never shown by colour alone.

### Contrast (WCAG 2.1)

| Text | On canvas `#4C72A2` | On card `#151F2D` | On sidebar `#101825` |
|---|---|---|---|
| `primary` (white) | 4.96, AA | 16.6 | 17.8 |
| `heading` (ivory) | 4.41, AA large only | 14.8 | 15.8 |
| `secondary` | 3.92, AA large only | 13.1 | 14.1 |
| `muted` (light blue) | 2.6, fails | 8.7 | 9.3 |

These numbers are the reason for these rules:
- On the canvas, body and small text is `text-primary`. `text-heading` is only for titles 20px and up
  (the page title, section headings). Never put `secondary` or `muted` text on the canvas.
- On dark surfaces, any text token is fine.
- Ivory bars on the track measure 8.3:1. The track against the card is 1.8:1, which is fine because the
  track is decorative and every bar has its value written beside it.

## Typography

- The system font stack (`--font-sans`). No webfonts are downloaded or embedded.
- Orbit's two smallest sizes are one step larger than Tailwind's defaults, set in `@theme`: `text-xs` is
  13px and `text-sm` is 15px. Navigation labels are `text-base` (16px). Don't use arbitrary sizes below
  `text-xs`.
- Scale: page title `text-3xl font-semibold tracking-tight`; section heading `text-xl font-semibold`; card
  title `text-base font-semibold`; stat value `text-3xl font-semibold`; body `text-sm`/`text-base`; chart
  labels `text-sm`, with counts in `text-xs`.
- Numbers use `tabular-nums`. All formatting goes through `src/format.ts` (`formatCount`, `formatPercent`,
  `plural`, `formatDateTime`, all `en-GB`), so the same number reads the same everywhere.

## Spacing and shape

- Layout spacing comes from five tokens in `index.css`. Each is a CSS variable stepped up at breakpoints
  and used as a Tailwind class. Change spacing there, not with one-off margins:

  | Class | Phones | 640px | 1024px | 1280px | 1920px |
  |---|---|---|---|---|---|
  | `px-page` (page sides) | 16 | 24 | 40 | 48 | 64 |
  | `py-page-y` (page top/bottom) | 32 | 32 | 48 | 48 | 48 |
  | `mt-section` (between major sections) | 40 | 40 | 48 | 48 | 48 |
  | `gap-cards` / `mt-cards` (between cards) | 20 | 20 | 24 | 24 | 24 |
  | `p-card` (inside cards) | 24 | 24 | 28 | 28 | 28 |

- Page content is fluid: it fills `<main>` (the viewport minus the sidebar) with no max-width, inset by
  `px-page`, so cards grow with the window. Don't add a centred max-width container.
- A section's heading and description sit `mt-5` above its cards.
- The desktop sidebar is `--spacing-sidebar` (15rem, 240px).
- Composition cards sit on a 12-column grid at `xl`: Field and University take 6 columns each, Graduation
  7, Gender 5. Long single-card lists (interests) split into two ranked columns from `lg`
  (`BarList columns={2}`), so no bar stretches across the full content width.
- Corners are `rounded-lg` on cards, `rounded-md` on controls, `rounded-full` on bars and avatars.
  There are no shadows on the canvas; only overlays (the mobile drawer and dialogs) have one.
- Pages scroll. Give each chart the height it needs; never squeeze a page into one screen.

## Components

| Component | File | Purpose |
|---|---|---|
| `AppShell` | `AppShell.tsx` | Skip link, sticky sidebar from `lg`, mobile top bar and drawer below it, `<main id="content">` |
| `Sidebar` | `Sidebar.tsx` | Brand and navigation, shared by the desktop sidebar and the mobile drawer |
| `OrbitMark`, `OrbitBrand` | `OrbitLogo.tsx` | The mark; the mark with the wordmark, linking home |
| `PageHeader` | `PageHeader.tsx` | Page title, description, meta line (source, freshness, refresh), top-right controls |
| `HeaderControls` | `HeaderControls.tsx` | Avatar from `/api/me`; the date-range and notification placeholders |
| `Section` | `Card.tsx` | A titled page section on the canvas |
| `Card`, `StatCard`, `ChartCard` | `Card.tsx` | Dark surfaces: plain, headline number, titled chart (a labelled region) |
| `BarList` | `BarList.tsx` | Horizontal bars on a fixed 0–100% track: a bar fills exactly its share of all approved members, never a share relative to the largest value. Keeps the given order (ranked, or chronological for graduation). Values with members get at least a 4px sliver. Optional "Show N more" and two columns |
| `ColumnChart` | `ColumnChart.tsx` | Columns against a 0-based percentage Y-axis with gridlines, in the given order; percentage above, label and count below, tooltip with both. Scrolls sideways on phones |
| `DonutChart` | `DonutChart.tsx` | Single-valued categories with 4 or fewer values, with a "Not recorded" remainder. Never for multi-valued categories. Segments are interactive: hover, Tab focus or tap shows name, share and "N of total members" in the hole, with the segment's colour; Escape or tapping elsewhere clears it. Pointers are hit-tested by angle (`donutGeometry.ts`), so tiny segments get at least 6% of the ring |
| `EmptyState`, `ErrorState`, `LoadingState` | `States.tsx` | Nothing to show; a failure with "Try again"; skeleton blocks |
| `Icon` | `Icon.tsx` | Orbit's 24px line icons, `currentColor`, decorative |
| `Dialog` | `Dialog.tsx` | A modal on the sidebar surface, over the drawer's backdrop: focus moves in and is trapped, Escape, the close button or the backdrop closes it (not while saving), focus returns to its opener. With `primaryButton` (ivory), `secondaryButton` (outlined), `fieldClass` and `FormError` (an ivory left border, an icon and words: no red) |
| Tables | `pages/AccessManagement.tsx` | On a `Card`, scrolling sideways on phones: `text-sm`, muted column heads, `border-icon` row rules, a row header for the person. Every action names its row for screen readers (`Remove x@kthais.com`) |

**Choosing a chart:**
- Horizontal bars (`BarList`) for ranked distributions (fields, universities, interests), on a fixed
  0–100% track of all members, so bar length always reads as the percentage written beside it.
- Columns (`ColumnChart`) for ordered scales (graduation years), always on a labelled percentage Y-axis
  starting at 0. The axis top is the next round number at or above the largest share (`percentAxis` in
  `chartAxis.ts`: 27% gives 0–30% in tens). Each column shows its percentage above it, its member count
  below its label, and a tooltip with both. On phones the columns scroll sideways (56px each) while the
  axis stays fixed.
- A donut only when the parts genuinely add up to the whole (single-valued, 4 or fewer values).
- Every visual has its exact value written next to it.

## Navigation

Sections are declared in `src/navigation.ts`.
- An item with an `href` is a built page, and links to it.
- An item without one is planned. It's dimmed, carries a small "Soon" label (13px muted text in an `icon`
  border), isn't a link or focusable, has a "coming soon" tooltip, and tells screen readers "coming soon,
  not available yet".
- An item with `adminOnly` (Access) is shown only to admins (`can_manage_access` from `/api/me`). That's
  presentation only: the API refuses everyone else.
- **To ship a section:** add its page, add its path to the switch in `App.tsx` (the path is the router
  while there are two pages), and give the item its `href`.

Don't add pages that only say "coming soon".

The top-right controls follow the same rule: only working controls look interactive.
- The account avatar reads `/api/me`.
- The notification bell is a disabled button.
- The date pill reads "Current snapshot" and is plain text until historical analytics (M3) exists.

## Responsive behaviour

| Width | Layout |
|---|---|
| < 640px | One column; stat cards stacked; date pill hidden |
| 640px–1023px | Stat cards two per row; charts one per row |
| ≥ 1024px (`lg`) | 15rem sidebar, sticky at full viewport height and scrolling on its own; mobile bar hidden; interests in two columns |
| ≥ 1280px (`xl`) | Stat cards four per row; composition on the 12-column grid; user name shown beside the avatar |

Below `lg`, a dark top bar holds the brand and a menu button. The menu opens a drawer that is a modal
dialog: focus moves into it and is trapped there, and Escape, the close button or the backdrop closes it,
returning focus to the menu button.

## Accessibility

- Landmarks: skip link, `nav` named "Main", `main`, a labelled `section` for every page section and chart
  card, one `h1` per page, then `h2` sections and `h3` cards.
- Every chart is a list with a name; each item's value is in text (`sr-only` where the visual has only
  numbers). SVG and bar shapes are `aria-hidden`.
- One focus style: a 2px ivory outline, visible on every surface. Disabled and planned items aren't
  focusable links.
- Loading is `role="status"`; failures are `role="alert"` with a retry; data notes are `role="status"`.
- Toggles use `aria-expanded` and `aria-controls`. The pulse animation respects `prefers-reduced-motion`.
- Check text contrast against the table above for any new pairing.

## Extending Orbit

1. Start every page with `PageHeader`. Group content in `Section`s, and put content on `Card`,
   `StatCard` or `ChartCard`.
2. Use only the tokens. A genuinely new colour needs a token in `index.css`, a row here, a contrast check
   and review.
3. Show only real backend data. Label populations, denominators and freshness. Never show fabricated
   trends, growth rates, notifications or filters.
4. Handle loading, empty and error states on every data view.
5. Keep dependencies minimal. Adopting a chart library (for M3 time series) needs a new ADR (see ADR 0002).
