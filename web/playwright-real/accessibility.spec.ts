import { AxeBuilder } from "@axe-core/playwright";
import type { Page } from "@playwright/test";
import { openRealMedia, openTask, saveProject, setRange } from "./actions";
import { expect, test } from "./fixtures";

async function expectNoAccessibilityViolations(page: Page, equivalentTargets: string[] = []) {
  const results = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])
    .analyze();
  const violations = results.violations.flatMap(({ id, nodes }) =>
    nodes.flatMap(({ target, failureSummary }) => {
      if (
        id === "target-size" &&
        target.length === 1 &&
        typeof target[0] === "string" &&
        equivalentTargets.includes(target[0])
      )
        return [];
      return [{ id, target, failureSummary }];
    }),
  );
  expect(violations).toEqual([]);
}

test("narrow Settings passes automated accessibility checks", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 844 });
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(page.getByRole("button", { name: "Back to editor" })).toBeFocused();
  await expectNoAccessibilityViolations(page);
  await page.getByRole("combobox", { name: "Go to settings section" }).selectOption("mcp");
  await expect(page.getByRole("textbox", { name: "Credential name" })).toBeVisible();
  await expectNoAccessibilityViolations(page);
});

test("loaded editor with active trim handles passes automated accessibility checks", async ({
  page,
}) => {
  await openRealMedia(page);
  await setRange(page, 1000, 3000);
  await saveProject(page);
  await expect(page.locator(".timeline-segment-select")).toHaveAccessibleName(
    "Segment 001 · included",
  );
  await expect(page.getByRole("slider", { name: "Resize cut 1 start" })).toBeVisible();
  await expect(page.getByRole("slider", { name: "Resize cut 1 end" })).toBeVisible();

  // Time-scaled targets can be narrow; Cuts supplies full-size selection and boundary controls.
  for (const control of [
    page.getByRole("button", { name: "Select cut 1" }),
    page.getByRole("textbox", { name: "Cut 1 In", exact: true }),
    page.getByRole("textbox", { name: "Cut 1 Out", exact: true }),
  ]) {
    await expect(control).toBeVisible();
    const bounds = await control.boundingBox();
    expect(bounds?.width).toBeGreaterThanOrEqual(24);
    expect(bounds?.height).toBeGreaterThanOrEqual(24);
  }
  await expectNoAccessibilityViolations(page, [
    ".timeline-segment-select",
    ".cut-handle-start",
    ".cut-handle-end",
  ]);
  await page.getByRole("button", { name: "Fit selected cut" }).click();
  await expect(page.getByRole("slider", { name: "Resize cut 1 start" })).toHaveCSS("width", "24px");
  await expectNoAccessibilityViolations(page);
  await openTask(page, "Export");
  await page.getByText("Export presets", { exact: true }).click();
  await expectNoAccessibilityViolations(page);
});
