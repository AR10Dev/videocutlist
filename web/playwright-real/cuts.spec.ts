import { expect } from "@playwright/test";
import { test } from "./fixtures";
import {
  addSegment,
  openRealMedia as openMedia,
  saveProject,
  openTask,
  startNewSegment,
  setRange,
  addSelectedMediaToProject,
} from "./actions";

test("marker shortcuts appear above the buttons on hover and focus", async ({ page }) => {
  await openMedia(page);
  const hint = page.getByRole("tooltip");
  for (const [name, key] of [
    ["Set in", "I"],
    ["Set out", "O"],
  ] as const) {
    const button = page.getByRole("button", { name, exact: true });
    await expect(button).toHaveText(name);
    await expect(button).toHaveAttribute("aria-keyshortcuts", key);
    await button.hover();
    await expect(hint).toHaveText(`Shortcut: ${key}`);
    const bounds = await button.boundingBox();
    await expect
      .poll(() => hint.evaluate((el) => el.getBoundingClientRect().bottom))
      .toBeLessThanOrEqual(bounds!.y + 1);
    await page.mouse.move(1, 1);
    await expect(hint).toBeHidden();
  }
  await page.getByRole("button", { name: "Set in", exact: true }).focus();
  await expect(hint).toHaveText("Shortcut: I");
  await page.keyboard.press("Escape");
  await expect(hint).toBeHidden();
});

test("task tabs expose selection, association, and keyboard navigation", async ({ page }) => {
  await page.goto("/");
  const detection = page.getByRole("tab", { name: "Auto-detect", exact: true });
  await expect(detection).toBeDisabled();
  await page.getByRole("button", { name: /sintel-trailer.mp4/ }).click();
  await page.getByRole("tab", { name: "Cuts", exact: true }).press("ArrowRight");
  await expect(page.getByRole("tab", { name: "Export", exact: true })).toBeFocused();
  await expect(detection).toBeDisabled();
  await page.getByRole("tab", { name: "Cuts", exact: true }).click();
  await addSelectedMediaToProject(page);
  await expect(detection).toBeEnabled();
  const cuts = page.getByRole("tab", { name: "Cuts", exact: true });
  const exportTab = page.getByRole("tab", { name: "Export", exact: true });
  await expect(cuts).toHaveAttribute("aria-selected", "true");
  await expect(cuts).toHaveAttribute("aria-controls", "cuts-tabpanel");
  await cuts.press("ArrowRight");
  await expect(detection).toBeFocused();
  await detection.press("ArrowRight");
  await expect(exportTab).toBeFocused();
  await expect(exportTab).toHaveAttribute("aria-selected", "true");
  await exportTab.press("ArrowRight");
  await expect(cuts).toBeFocused();
  await exportTab.press("ArrowLeft");
  await expect(detection).toBeFocused();
  await expect(detection).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tabpanel", { name: "Auto-detect" })).toBeVisible();
});

test("typing a cut label keeps its input mounted across edits, selection, and reorder", async ({
  page,
}) => {
  await openMedia(page);
  await setRange(page, 100, 700);
  await startNewSegment(page);
  await setRange(page, 800, 900);
  const rows = page.getByRole("list", { name: "Selected cuts" }).getByRole("listitem");
  await expect(rows.nth(0)).toContainText("00:00.100");
  await expect(rows.nth(0)).toContainText("00:00.700");
  await expect(rows.nth(0).getByText("Segment 001", { exact: true })).toBeVisible();
  await expect(rows.nth(1).getByText("Segment 002", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Set in", exact: true })).toBeEnabled();
  const first = rows.nth(0);
  await first.getByRole("button", { name: "Select cut 1" }).click();
  const label = first.getByRole("textbox", { name: "Label cut 1" });
  const originalId = await first.getAttribute("data-segment-id");
  await label.fill("");
  await label.focus();
  for (const letter of "Opening") {
    await page.keyboard.type(letter);
    await expect(label).toBeFocused();
  }
  await expect(label).toHaveValue("Opening");
  await rows.nth(1).getByRole("button", { name: "Select cut 2" }).click();
  await expect(first.getByRole("textbox", { name: "Label cut 1" })).toBeHidden();
  await first.getByRole("button", { name: "Select cut 1" }).click();
  await expect(label).toHaveValue("Opening");
  await first.getByRole("button", { name: "Move cut 1 down" }).press("Enter");
  const moved = rows.nth(1);
  await expect(moved.getByRole("button", { name: "Select cut 2" })).toBeFocused();
  await expect(moved).toHaveAttribute("data-segment-id", originalId!);
  await expect(moved.getByRole("textbox", { name: "Label cut 2" })).toHaveValue("Opening");
  await moved.getByRole("textbox", { name: "Label cut 2" }).focus();
  await page.keyboard.type("!");
  await expect(moved.getByRole("textbox", { name: "Label cut 2" })).toBeFocused();
  await expect(moved.getByRole("textbox", { name: "Label cut 2" })).toHaveValue("Opening!");
  await moved.getByRole("button", { name: "Remove cut 2" }).click();
  await expect(rows).toHaveCount(1);
  await expect(rows.nth(0)).toContainText("00:00.800");
  await expect(rows.nth(0).getByRole("button", { name: "Select cut 1" })).toBeFocused();
});

test("batch edits follow checked cuts across reordering and undo once per action", async ({
  page,
}) => {
  await openMedia(page);
  await addSegment(page, 1000, 2000);
  await addSegment(page, 3000, 4000, true);
  await addSegment(page, 5000, 6000, true);
  const rows = page.getByRole("list", { name: "Selected cuts" }).getByRole("listitem");
  const select = (n: number) =>
    page.getByRole("checkbox", { name: `Select cut ${n} for batch editing` });
  const batch = page.getByRole("group", { name: "Batch edit cuts" });
  const remove = batch.getByRole("button", { name: "Delete selected cuts" });
  const summary = page.locator(".cut-summary");
  const timeline = page.getByRole("heading", { name: "Timeline" });
  await expect(remove).toBeDisabled();
  await batch.getByRole("button", { name: "Select all" }).click();
  await expect(batch.getByRole("status")).toHaveText("3 selected");
  await batch.getByRole("button", { name: "Select none" }).click();
  await expect(batch.getByRole("status")).toHaveText("0 selected");
  await select(1).press("Space");
  await select(2).check();
  await expect(page.getByLabel("Label cut 3")).toHaveValue("Segment 003");
  await page.getByRole("button", { name: "Move cut 3 up" }).press("Enter");
  await expect(select(2)).not.toBeChecked();
  await expect(select(3)).toBeChecked();
  await batch.getByRole("button", { name: "Exclude selected cuts" }).click();
  await expect(summary).toHaveText("3 cuts · 1 included · 00:01.000");
  await timeline.press("Control+z");
  await expect(summary).toHaveText("3 cuts · 00:03.000");
  await timeline.press("Control+y");
  await batch.getByRole("button", { name: "Include selected cuts" }).click();
  await expect(summary).toHaveText("3 cuts · 00:03.000");
  await timeline.press("Control+z");
  await expect(summary).toHaveText("3 cuts · 1 included · 00:01.000");
  await remove.click();
  await expect(rows).toHaveCount(1);
  await expect(page.getByLabel("Label cut 1")).toHaveValue("Segment 003");
  await expect(remove).toBeDisabled();
  await timeline.press("Control+z");
  await expect(summary).toHaveText("3 cuts · 1 included · 00:01.000");
  await expect(batch.getByRole("status")).toHaveText("0 selected");
});

test("batch selection clears on item switches and deleting all cuts returns focus to Cuts", async ({
  page,
}) => {
  await openMedia(page);
  await addSegment(page, 1000, 2000);
  await addSegment(page, 3000, 4000, true);
  const selectAll = page.getByRole("button", { name: "Select all" });
  const remove = page.getByRole("button", { name: "Delete selected cuts" });
  await selectAll.click();
  await expect(remove).toBeEnabled();
  await page.getByRole("button", { name: "Select sintel-trailer.mkv" }).click();
  await page.getByRole("button", { name: "Select sintel-trailer.mp4" }).click();
  await expect(remove).toBeDisabled();
  await selectAll.click();
  await remove.press("Enter");
  await expect(page.getByText("Press I and O to mark a cut.")).toBeVisible();
  await expect(page.getByRole("tab", { name: "Cuts" })).toBeFocused();
  await page.getByRole("heading", { name: "Timeline" }).press("Control+z");
  await expect(page.locator(".cut-summary")).toHaveText("2 cuts · 00:02.000");
  await expect(remove).toBeDisabled();
});

test("dragging a cut grip changes only export order, once, on release", async ({ page }) => {
  await openMedia(page);
  await addSegment(page, 1000, 2000);
  await addSegment(page, 3000, 4000, true);
  await addSegment(page, 5000, 6000, true);
  const rows = page.getByRole("list", { name: "Selected cuts" }).getByRole("listitem");
  const names = rows.locator("strong");
  const original = ["Segment 001", "Segment 002", "Segment 003"];
  const moved = ["Segment 003", "Segment 001", "Segment 002"];
  const drag = async () => {
    const handle = rows.last().getByTitle("Drag to change export order");
    await expect(handle).toBeInViewport();
    const source = (await handle.boundingBox())!;
    const target = (await rows.first().boundingBox())!;
    const x = source.x + source.width / 2;
    await page.mouse.move(x, source.y + source.height / 2);
    await page.mouse.down();
    await page.mouse.move(x, target.y + 4, { steps: 4 });
    await expect(rows.first()).toHaveAttribute("data-drop", "before");
    await expect(names).toHaveText(original);
  };
  await drag();
  await page.locator("body").dispatchEvent("keydown", { key: "Escape", keyCode: 229 });
  await expect(rows.first()).toHaveAttribute("data-drop", "before");
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(page.locator("[data-drop]")).toHaveCount(0);
  await expect(names).toHaveText(original);
  await drag();
  await page.mouse.up();
  await expect(names).toHaveText(moved);
  await expect(page.getByLabel("Label cut 1")).toHaveValue("Segment 003");
  await page.getByRole("heading", { name: "Timeline" }).focus();
  await page.keyboard.press("Control+z");
  await expect(names).toHaveText(original);
  await expect(page.getByLabel("Label cut 3")).toHaveValue("Segment 003");
  await page.keyboard.press("Control+y");
  await expect(names).toHaveText(moved);
  const saved = await saveProject(page);
  expect(saved.items[0]?.segments.map(({ startMs, endMs }) => [startMs, endMs])).toEqual([
    [5000, 6000],
    [1000, 2000],
    [3000, 4000],
  ]);
});

test("dragging at the drawer edge scrolls down and keeps the dropped cut in view", async ({
  page,
}) => {
  await page.setViewportSize({ width: 568, height: 320 });
  await openMedia(page);
  for (let i = 0; i < 8; i++) await addSegment(page, i * 3000, i * 3000 + 2000, i > 0);
  await openTask(page, "Cuts");
  const drawer = page.getByRole("dialog", { name: "Segments and workspace tasks" });
  const grips = drawer.getByTitle("Drag to change export order");
  await drawer.evaluate((panel) => panel.scrollTo(0, 0));
  await expect(grips.last()).not.toBeInViewport();
  const first = (await grips.first().boundingBox())!;
  const bounds = (await drawer.boundingBox())!;
  const x = first.x + first.width / 2;
  await page.mouse.move(x, first.y + first.height / 2);
  await page.mouse.down();
  await page.mouse.move(x, bounds.y + bounds.height - 8);
  await expect(drawer.locator('[data-drop="after"]')).toContainText("Segment 008");
  await page.mouse.up();
  await expect(drawer.getByRole("button", { name: "Select cut 8: Segment 001" })).toBeInViewport();
  await expect(drawer.getByLabel("Label cut 7")).toHaveValue("Segment 008");
});

test("timecode fields wait for IME composition before committing or cancelling", async ({
  page,
}) => {
  await openMedia(page);
  await setRange(page, 1000, 3000);
  const summary = page.locator(".cut-summary");
  const start = page.getByRole("textbox", { name: "Cut 1 In", exact: true });
  await expect(summary).toHaveText("1 cut · 00:02.000");
  await start.fill("00:01.500");
  await start.dispatchEvent("keydown", { key: "Enter", bubbles: true, isComposing: true });
  await start.dispatchEvent("keydown", { key: "Escape", bubbles: true, isComposing: true });
  await expect(start).toBeFocused();
  await expect(start).toHaveValue("00:01.500");
  await expect(summary).toHaveText("1 cut · 00:02.000");
  await start.press("Enter");
  await expect(summary).toHaveText("1 cut · 00:01.500");

  const end = page.getByRole("textbox", { name: "Cut 1 Out", exact: true });
  await end.fill("00:04.000");
  await end.dispatchEvent("keydown", { key: "Enter", bubbles: true, keyCode: 229 });
  await expect(summary).toHaveText("1 cut · 00:01.500");
  await end.press("Enter");
  await expect(summary).toHaveText("1 cut · 00:02.500");
  await end.fill("00:05.000");
  await end.press("Escape");
  await expect(end).toHaveValue("00:04.000");
});

test("each timecode field keeps its own validation message", async ({ page }) => {
  await openMedia(page);
  await setRange(page, 1000, 3000);
  const start = page.getByRole("textbox", { name: "Cut 1 In", exact: true });
  const end = page.getByRole("textbox", { name: "Cut 1 Out", exact: true });
  await start.fill("not a timecode");
  await expect(start).toHaveAttribute("aria-invalid", "false");
  await start.press("Tab");
  await expect(start).toHaveAttribute("aria-invalid", "true");
  await expect(start).toHaveAccessibleDescription("Enter a timecode like 00:01.500.");
  await expect(page.getByRole("status").filter({ hasText: "Cut 1 In:" })).toHaveText(
    "Cut 1 In: Enter a timecode like 00:01.500.",
  );
  await expect(end).toHaveAttribute("aria-invalid", "false");

  await end.fill("00:00.500");
  await end.press("Enter");
  await expect(end).toHaveAccessibleDescription(
    "Keep In before Out without overlapping another cut.",
  );
  await expect(start).toHaveAccessibleDescription("Enter a timecode like 00:01.500.");
  await end.press("Escape");
  await expect(end).toHaveValue("00:03.000");
  await expect(end).not.toHaveAttribute("aria-describedby");
  await expect(start).toHaveAttribute("aria-invalid", "true");

  await start.fill("00:01.500");
  await expect(start).toHaveAttribute("aria-invalid", "false");
  await start.press("Enter");
  await expect(page.locator(".cut-summary")).toHaveText("1 cut · 00:01.500");
});

test("Ctrl+wheel zooms at the cursor without seeking or changing cuts", async ({ page }) => {
  await openMedia(page);
  await setRange(page, 5000, 20000);
  const playhead = page.getByRole("slider", { name: "Timeline playhead" });
  const initialTime = await playhead.inputValue();
  const timeline = page.locator(".timeline-visual");
  const bounds = (await timeline.boundingBox())!;
  const x = Math.round(bounds.x + bounds.width * 0.73);
  const fraction = (x - bounds.x) / bounds.width;
  const scale = async () => (await timeline.boundingBox())!.width / bounds.width;
  const drift = async () => {
    const box = (await timeline.boundingBox())!;
    return Math.abs(box.x + fraction * box.width - x);
  };

  await page.mouse.move(x, bounds.y + bounds.height / 2);
  await page.keyboard.down("Control");
  await page.mouse.wheel(0, -100);
  await expect.poll(scale).toBeGreaterThan(1);
  await expect.poll(drift).toBeLessThan(1);
  await page.mouse.wheel(0, -2000);
  await expect.poll(scale).toBe(16);
  await expect.poll(drift).toBeLessThan(1);
  await page.mouse.wheel(0, 100);
  await expect.poll(scale).toBeLessThan(16);
  await expect.poll(drift).toBeLessThan(1);
  await page.mouse.wheel(0, 2000);
  await expect.poll(scale).toBe(1);
  await page.keyboard.up("Control");
  await expect(playhead).toHaveValue(initialTime);
  await expect(page.getByRole("slider", { name: "Resize cut 1 end" })).toHaveAttribute(
    "aria-valuenow",
    "20000",
  );
});

test("wheel panning during a drag cannot change the drop behind the preview", async ({ page }) => {
  await openMedia(page);
  await setRange(page, 10000, 17000);
  await page.getByRole("button", { name: "Fit selected cut" }).click();
  const lanes = page.getByRole("group", { name: "Timeline lanes" });
  await expect.poll(() => lanes.evaluate((e) => e.scrollLeft)).toBeGreaterThan(0);
  const box = (await page.locator(".timeline-segment-select").boundingBox())!;
  const x = box.x + box.width / 2;
  const y = box.y + box.height / 2;
  const start = page.getByRole("slider", { name: "Resize cut 1 start" });
  await page.mouse.move(x, y);
  await page.keyboard.down("Shift");
  await page.mouse.down();
  await page.mouse.move(x + 40, y);
  await expect(start).not.toHaveAttribute("aria-valuenow", "10000");
  const preview = await start.getAttribute("aria-valuenow");
  const offset = await lanes.evaluate((e) => e.scrollLeft);
  await lanes.dispatchEvent("wheel", { deltaY: 120, shiftKey: true });
  expect(await lanes.evaluate((e) => e.scrollLeft)).toBe(offset);
  await page.mouse.up();
  await page.keyboard.up("Shift");
  await expect(start).toHaveAttribute("aria-valuenow", preview!);
});

test("dragging a cut uses the pending In edit and undo restores it", async ({ page }) => {
  await openMedia(page);
  await setRange(page, 5000, 12000);
  const playhead = page.getByLabel("Timeline playhead");
  await playhead.fill("18000");
  const scale =
    (await page.locator(".timeline-visual").boundingBox())!.width /
    Number(await playhead.getAttribute("max"));
  const start = page.getByLabel("Cut 1 In", { exact: true });
  const end = page.getByLabel("Cut 1 Out", { exact: true });
  await start.fill("00:06.000");
  const box = (await page.locator(".timeline-segment-select").boundingBox())!;
  const x = box.x + box.width / 2;
  const y = box.y + box.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 12000 * scale, y, { steps: 4 });
  await page.mouse.up();
  await page.getByRole("heading", { name: "Timeline" }).focus();
  await expect(start).toHaveValue("00:18.000");
  await expect(end).toHaveValue("00:24.000");
  await page.keyboard.press("Control+z");
  await expect(start).toHaveValue("00:06.000");
  await expect(end).toHaveValue("00:12.000");
  await page.keyboard.press("Control+z");
  await expect(start).toHaveValue("00:05.000");
});

test("dragging previews a cut, snaps both edges and commits only valid drops", async ({ page }) => {
  await openMedia(page);
  await setRange(page, 5000, 12000);
  await startNewSegment(page);
  await setRange(page, 30000, 38000);
  const playhead = page.getByLabel("Timeline playhead");
  await playhead.fill("18000");
  const px =
    (await page.locator(".timeline-visual").boundingBox())!.width /
    Number(await playhead.getAttribute("max"));
  const cut = page.locator(".timeline-segment-select").first();
  const start = page.getByRole("slider", { name: "Resize cut 1 start" });
  const end = page.getByRole("slider", { name: "Resize cut 1 end" });
  const drag = async (offset: number) => {
    const box = (await cut.boundingBox())!;
    const x = box.x + box.width / 2;
    const y = box.y + box.height / 2;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + offset, y, { steps: 5 });
  };
  await drag(13000 * px + 4);
  await expect(playhead).toHaveValue("18000");
  await expect(start).toHaveAttribute("aria-valuenow", "18000");
  await page.keyboard.down("Shift");
  await expect(start).not.toHaveAttribute("aria-valuenow", "18000");
  await page.keyboard.up("Shift");
  await expect(start).toHaveAttribute("aria-valuenow", "18000");
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(page.getByRole("button", { name: "Select cut 1" })).toContainText("00:05.000");

  await drag(18000 * px - 4);
  await expect(end).toHaveAttribute("aria-valuenow", "30000");
  await page.mouse.up();
  await expect(start).toHaveAttribute("aria-valuenow", "23000");
  await expect(end).toHaveAttribute("aria-valuenow", "30000");
  await drag(4000 * px);
  await page.mouse.up();
  await expect(start).toHaveAttribute("aria-valuenow", "23000");
  await page.getByRole("heading", { name: "Timeline" }).focus();
  await page.keyboard.press("Control+z");
  await expect(start).toHaveAttribute("aria-valuenow", "5000");
  await page.keyboard.press("Control+y");
  await expect(start).toHaveAttribute("aria-valuenow", "23000");
  await expect(playhead).toHaveValue("18000");
});

test("a timeline drag ignores other pointers and rolls back if capture is lost", async ({
  page,
}) => {
  await openMedia(page);
  await setRange(page, 5000, 20000);
  const timeline = page.locator(".timeline-visual");
  const playhead = page.getByRole("slider", { name: "Timeline playhead" });
  const bounds = (await timeline.boundingBox())!;
  const width = bounds.width;
  const y = bounds.y + bounds.height / 2;
  const seekX = bounds.x + width * 0.75;
  const initial = await playhead.inputValue();
  await page.mouse.click(seekX, y, { button: "right" });
  await expect(playhead).toHaveValue(initial);
  await page.mouse.click(seekX, y);
  await expect(playhead).not.toHaveValue(initial);

  const committedTime = await playhead.inputValue();
  await page.mouse.move(bounds.x + width * 0.5, y);
  const seek = page.waitForRequest((request) => {
    const center = new URL(request.url()).searchParams.get("centerMs");
    return center !== null && center !== committedTime;
  });
  await page.mouse.down();
  await seek;
  const restore = page.waitForRequest(
    (request) => new URL(request.url()).searchParams.get("centerMs") === committedTime,
  );
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(playhead).toHaveValue(committedTime);
  await restore;

  const end = page.getByRole("slider", { name: "Resize cut 1 end" });
  const endBox = (await end.boundingBox())!;
  const x = endBox.x + endBox.width / 2;
  const handleY = endBox.y + endBox.height / 2;
  expect(handleY).toBeLessThan(y);
  await page.mouse.move(x, handleY);
  await page.mouse.down();
  await page.mouse.move(x, y - bounds.height);
  await expect(end).toHaveAttribute("aria-valuenow", "20000");
  await page.mouse.move(x + width * 0.1, y - bounds.height);
  await expect(end).not.toHaveAttribute("aria-valuenow", "20000");
  const preview = (await end.getAttribute("aria-valuenow"))!;
  await timeline.dispatchEvent("pointermove", {
    pointerId: 99,
    pointerType: "touch",
    clientX: x,
    bubbles: true,
  });
  await timeline.dispatchEvent("pointerup", { pointerId: 99, pointerType: "touch", bubbles: true });
  await expect(end).toHaveAttribute("aria-valuenow", preview);
  await page.mouse.move(x + width * 0.15, y);
  await expect(end).not.toHaveAttribute("aria-valuenow", preview);

  await timeline.evaluate((element: HTMLDivElement) => {
    element.addEventListener(
      "pointermove",
      (event) => element.releasePointerCapture(event.pointerId),
      { once: true },
    );
  });
  await page.mouse.move(x + width * 0.16, y);
  await page.mouse.move(x + width * 0.17, y);
  await expect(end).toHaveAttribute("aria-valuenow", "20000");
  await page.mouse.up();
  await expect(end).toHaveAttribute("aria-valuenow", "20000");

  await page.mouse.move(x, handleY);
  await page.mouse.down();
  await page.mouse.move(x + width * 0.1, handleY);
  await expect(end).not.toHaveAttribute("aria-valuenow", "20000");
  const committed = (await end.getAttribute("aria-valuenow"))!;
  await page.mouse.up();
  await expect(end).toHaveAttribute("aria-valuenow", committed);
  await page.getByRole("heading", { name: "Timeline" }).focus();
  await page.keyboard.press("Control+z");
  await expect(end).toHaveAttribute("aria-valuenow", "20000");
});

test("adds, selects, splits, and safely removes cuts with the redesigned controls", async ({
  page,
}) => {
  await openMedia(page);
  await expect(page.getByRole("tab", { name: "Cuts" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByText("Press I and O to mark a cut.")).toBeVisible();

  await setRange(page, 1000, 3000);
  await expect(page.locator(".cut-summary")).toHaveText("1 cut · 00:02.000");
  await page.getByRole("checkbox", { name: "Include cut 1 in export" }).uncheck();
  await expect(page.locator(".cut-summary")).toHaveText("1 cut · 0 included · 00:00.000");
  await page.getByRole("checkbox", { name: "Include cut 1 in export" }).check();
  await expect(page.locator(".cut-summary")).toHaveText("1 cut · 00:02.000");
  const cuts = page.getByRole("list", { name: /Selected cuts/ }).getByRole("listitem");
  await expect(cuts).toHaveCount(1);
  await expect(cuts.first().getByRole("button", { name: "Select cut 1" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  const startHandle = page.getByRole("slider", { name: "Resize cut 1 start" });
  await startHandle.focus();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("ArrowUp");
  await expect(startHandle).toBeFocused();
  await expect(startHandle).toHaveAttribute("aria-valuenow", "1200");
  await page.keyboard.press("ArrowLeft");
  await page.keyboard.press("ArrowDown");
  await expect(startHandle).toHaveAttribute("aria-valuenow", "1000");

  await page.getByLabel("Timeline playhead").fill("2000");
  await page.getByRole("heading", { name: "Timeline" }).focus();
  await page.keyboard.press("b");
  await expect(cuts).toHaveCount(2);
  await page.getByRole("button", { name: "Move cut 2 up" }).click();
  await expect(cuts.first().getByRole("button", { name: "Select cut 1" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await page.getByLabel("Label cut 1").focus();
  await page.keyboard.press("Backspace");
  await expect(cuts).toHaveCount(2);
  await page.getByRole("heading", { name: "Timeline" }).focus();
  await page.keyboard.press("Delete");
  await expect(cuts).toHaveCount(1);

  await expect(page.locator(".timeline-visual")).toBeVisible();
  await openTask(page, "Export");
  await expect(page.getByLabel(/Output arrangement/)).toBeHidden();
  await page.locator(".export-options > summary").click();
  await expect(page.getByRole("option", { name: "One file per video" })).toHaveAttribute(
    "value",
    "merge",
  );
  await expect(page.getByRole("option", { name: "One file per cut" })).toHaveAttribute(
    "value",
    "separate",
  );
  await expect(page.getByLabel("Processing")).toContainText("Fast copy");
  await expect(page.getByRole("option", { name: "Fast copy" })).toHaveAttribute(
    "title",
    /not frame-exact/,
  );
});
