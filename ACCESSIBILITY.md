# Accessibility

The site aims to meet [WCAG 2.2](https://www.w3.org/TR/WCAG22/) level AA. It has
not been audited, so this is a goal and not a claim of conformance.

## What is in place

- **Not colour alone.** Every status is an icon and a word (✓ Passed, ✕ Failed,
  – Skipped). Bars repeat their numbers as text, and failed segments are hatched.
- **Keyboard.** Everything works without a mouse, using native controls. Focus is
  always visible, and a skip link jumps to the main content.
- **Screen readers.** Pages use landmarks, a heading outline, and tables with
  captions and header cells. Sort order is exposed with `aria-sort`, and filter
  results are announced.
- **Charts.** Each chart has a text summary and a "Show as table" alternative.
- **Display.** Light and dark themes, both with AA text contrast. The site
  follows the system setting and also honours increased contrast, forced colours
  (Windows high contrast) and reduced motion. Layout holds at 200% zoom and on
  narrow screens.
- **Language.** English and Japanese, with the page language set to match.

## Known limitations

- Hovering the chart for exact values needs a pointer. The table alternative
  has the same values.
- Check names and failure details come from the emulator's score files and are
  in English only.
- Not yet tested with screen readers, and the colours have not been run through
  a colour-vision simulator.

## Reporting a problem

Please [open an issue](https://github.com/cia-rana/aws-emulator-evaluation/issues)
with the page, your browser and any assistive technology you use.
