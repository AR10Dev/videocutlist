import { expect } from "@playwright/test";
import { test } from "./fixtures";
import {
  openRealMedia as openMedia,
  openTask,
  startNewSegment,
  setRange,
  addSelectedMediaToProject,
} from "./actions";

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
  await expect(page.getByText("Segment 001", { exact: true }).first()).toBeVisible();
  await expect(page.getByText("Segment 002", { exact: true }).first()).toBeVisible();
  await expect(page.getByRole("button", { name: "Set in", exact: true })).toBeEnabled();
  const first = rows.nth(0);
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
  await expect(first.getByRole("textbox", { name: "Label cut 1" })).toHaveValue("Opening");
  await first.locator(".cut-menu summary").click();
  await first.getByRole("button", { name: "Move cut 1 down" }).click();
  const moved = rows.nth(1);
  await expect(moved).toHaveAttribute("data-segment-id", originalId!);
  await expect(moved.getByRole("textbox", { name: "Label cut 2" })).toHaveValue("Opening");
  await moved.getByRole("textbox", { name: "Label cut 2" }).focus();
  await page.keyboard.type("!");
  await expect(moved.getByRole("textbox", { name: "Label cut 2" })).toBeFocused();
  await expect(moved.getByRole("textbox", { name: "Label cut 2" })).toHaveValue("Opening!");
  await moved.getByRole("button", { name: "Remove cut 2" }).click();
  await expect(rows).toHaveCount(1);
  await expect(rows.nth(0)).toContainText("00:00.800");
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
  await cuts.first().locator(".cut-menu summary").click();
  await page.getByRole("button", { name: /Move cut 1 down/ }).click();
  await expect(cuts.first().getByRole("button", { name: "Select cut 1" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await page.getByLabel("Label cut 2").focus();
  await page.keyboard.press("Backspace");
  await expect(cuts).toHaveCount(2);
  await page.getByRole("heading", { name: "Timeline" }).focus();
  await page.keyboard.press("Delete");
  await expect(cuts).toHaveCount(1);

  await expect(page.locator(".timeline-visual")).toBeVisible();
  await openTask(page, "Export");
  await expect(page.getByLabel(/Output arrangement/)).toBeHidden();
  await page.locator(".export-options > summary").click();
  await expect(page.getByLabel(/Output arrangement/)).toContainText("Combine selected cuts");
  await expect(page.getByLabel("Processing")).toContainText("Fast copy");
  await expect(page.getByRole("option", { name: "Fast copy" })).toHaveAttribute(
    "title",
    /not frame-exact/,
  );
});
