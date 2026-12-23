# List Monitor

Scratch player list monitors use the existing `monitor` stage shape with
`"mode": "list"` (or the numeric SPX mode `4`). Bind `val` to a `List`, a slice,
an array, or a getter returning one of these; both `items` and `getVar:items`
are accepted. Set `target` to a sprite name for a sprite-local list.

The monitor shows one-based row numbers, literal item text, `(empty)`, and the
list length. Long items are clipped with an ellipsis. The wheel, trackpad, touch
drag, and scrollbar scroll the list. Only visible rows are drawn, and updates
preserve the scroll position, clamping it when the list shrinks.

Writable `List` and non-nil `*List` fields support editing directly on the stage.
Click a row to edit it. Press **Enter** or move focus away to commit, or press
**Escape** to cancel. Click **+** to append an item or **×** on the selected row
to delete it. These changes update the underlying Go list. If the monitor
detects a change to the Go list before applying pending edits, it discards
those edits and displays the current Go list. Slices, arrays, and getter
results are read-only.

`width` and `height` default to 100 × 200 when absent or zero, with minimums of
100 × 60. `size` is the existing monitor scale (default 1); `x` and `y` retain
SPX's centered stage coordinates. The default item color is Scratch list orange
(`#ff661a`); `color` can override it. Use `showVar` / `hideVar` or the existing
widget `show` / `hide` methods to control visibility.

After building the matching engine and Go bindings, run from the repository root:

```sh
go run ./cmd/spx rune --path ./test/StageListMonitor
```

The example includes 10,007 items and an empty list. Scroll to the middle, then
press **A** to append, **R** to replace the first item, **D** to delete the first
item, **C** to clear, and **H** to hide/show the populated monitor. Clearing while
scrolled should display `(empty)` and `length 0`, with no stale rows.

Reference behavior comes from the local Scratch GUI's `list-monitor.jsx`,
`list-monitor-scroller.jsx`, and `containers/list-monitor.jsx`.

## Manual acceptance checks

Keep the launch terminal visible. Restart the example for fresh data between
sections. Tap shortcuts once unless a step calls for a hold. Press **Space**
outside the editor to read the Go list length, visibility flag, first eight
rows and last row. Row numbers match the stage. Strings are quoted so a tab
appears as `\t`, a newline as `\n` and a literal backslash as `\\`.
Space itself triggers the game keyboard probe. Let all keys go before
starting each check.

### Keyboard isolation and release

1. With no editor active, hold **Shift** for a second. Expect both
   `OnKey Shift` and `OnKey Any`, and `KeyPressed Shift=true Any=true`.
   Release it. Both states should return to false. Events may repeat.
   State is sampled every 20 ms and logged on changes, so hold keys long
   enough to see the transitions.
2. Click the blank fourth row. Type **a r d c h** without spaces, then
   **Shift+A** and **Shift+1**. Hold Shift briefly during each combination.
   Expect `ardchA!` on a US layout. No game event or pressed-state log
   should appear during typing. The list stays visible at 10,007 items
   with 苹果 first. Press **Enter**, then **Space** after editing ends.
   Only row 4 should have changed. Repeat with **Escape** to cancel a
   different draft, then with a click on another row to commit on blur.
   Exit the second editor before inspecting the Go values.
3. Hold **Shift** in the game, click a row while holding it, then release
   Shift inside the editor. The original press is expected. Both states
   must return to false on release. Type another shifted letter and check
   that no new game press appears. Cancel with **Escape**.
4. Now tap **A**. Space should report 10,008 rows with `"added"` last.
   **R** sets row 1 to `"changed"`. **D** removes it and promotes the
   original number to row 1. **H** hides only items. Press **A** while
   hidden, then **H** again. Expect 10,008 rows including the new tail.
   Scroll into the middle and press **C**. Check the empty display and
   Go length 0. **A** should restore one row.

### Ordered edits and competing writes

1. Start fresh. Replace row 1 with `alpha`, commit, then use **+** and
   enter `tail` in the new last row. Commit and inspect with **Space**.
   Expect length 10,008, first `alpha`, last `tail`. Select the last row
   and click **×**. Expect 10,007 rows and last `10007`. Toggle **H** twice
   and confirm that the edits persist. The separate empty monitor stays empty.
2. With no editor active, tap **T** once. Within five seconds edit row 1
   to `draft` and leave it open without submitting or clicking elsewhere.
   Wait for `Go replaced row 1`. The timer prefixes the committed Go value
   with `timer: `. The monitor should discard the stale draft and show
   `timer: alpha`. Check with **Space** after the refresh. A subsequent
   normal edit should commit successfully.

### Special characters

1. Start fresh and press **Space**. Expect these values in the terminal.

   ```text
   row 7 = "first line\nsecond line"
   row 8 = "中文😃\"Q\"\\path\tend"
   ```

2. Edit row 8, move to the end without replacing the selection, append
   `X`, and commit. Space should show `"中文😃\"Q\"\\path\tendX"`.
   Changing the suffix forces a UI-to-Go update. Verify the actual Go
   value even if the stage clips the text or lacks an emoji glyph.
3. Open row 7 and submit without changing it. Space should still show
   the original newline. The single-line editor removes line breaks from
   its preview and preserves the original value for an untouched preview.
   A changed preview commits single-line text. This check covers preservation
   only. It cannot demonstrate a new literal newline crossing the JSON bridge.
