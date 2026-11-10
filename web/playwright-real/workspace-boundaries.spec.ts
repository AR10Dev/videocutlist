import { expect, test } from "./fixtures";
import { addSegment, setRange } from "./actions";

test("switching project items restores their cuts and mute state", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Select sintel-trailer.mp4" }).click();
  await setRange(page, 1000, 3000);
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(1);
  await page.getByRole("button", { name: "Mute preview", exact: true }).click();
  await expect(page.getByRole("button", { name: "Unmute preview", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Select sintel-trailer.mkv" }).click();
  await expect(page.getByRole("button", { name: "Unmute preview", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Unmute preview", exact: true }).click();
  await setRange(page, 1000, 3000);
  await addSegment(page, 4000, 6000, true);
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);

  await page.getByRole("button", { name: "Select sintel-trailer.mp4" }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(1);
  await expect(page.getByRole("button", { name: "Unmute preview", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Select sintel-trailer.mkv" }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  await expect(page.getByRole("button", { name: "Mute preview", exact: true })).toBeVisible();
});

test("same-item activation discards an incomplete range", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Select sintel-trailer.mp4" }).click();
  await setRange(page, 1000, 3000);
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(1);

  await page.getByLabel("Timeline playhead").fill("4000");
  await page.getByRole("button", { name: "Set in" }).click();
  const description = page.locator("#timeline-description");
  await expect(description).toContainText("In marker 00:04.000");
  await expect(description).toContainText("Out marker unset");

  await page.getByRole("button", { name: "Select sintel-trailer.mp4" }).click();
  await expect(description).toContainText("In marker unset");
  await expect(description).toContainText("Out marker unset");
  await page.getByLabel("Timeline playhead").fill("6000");
  await page.getByRole("button", { name: "Set out" }).click();
  await expect(description).toContainText("In marker unset");
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(1);
});

test("pressing Start again creates a second segment without overwriting the first", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Select sintel-trailer.mp4" }).click();
  const playhead = page.getByLabel("Timeline playhead");
  await playhead.fill("100");
  await page.getByRole("button", { name: "Set in" }).click();
  await playhead.fill("300");
  await page.getByRole("button", { name: "Set out" }).click();
  await playhead.fill("500");
  await page.getByRole("button", { name: "Set in" }).click();
  await expect(page.locator("#timeline-description")).toContainText("In marker 00:00.500");
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(1);
  await playhead.fill("700");
  await page.getByRole("button", { name: "Set out" }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  await expect(
    page.getByRole("list", { name: "Selected cuts" }).getByRole("listitem").nth(0),
  ).toContainText("00:00.100");
  await expect(
    page.getByRole("list", { name: "Selected cuts" }).getByRole("listitem").nth(1),
  ).toContainText("00:00.500");
});
