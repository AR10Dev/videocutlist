import { expect } from "@playwright/test";
import { test } from "./fixtures";
import {
  addSelectedMediaToProject,
  openRealMedia as openMedia,
  saveProject,
  openTask,
  newProject,
  setRange,
} from "./actions";

test("source frames, keyframes and editing preferences follow the selected media", async ({
  page,
}) => {
  await openMedia(page);
  const playhead = page.getByLabel("Timeline playhead");
  await playhead.fill("0");
  await page.getByRole("button", { name: "Next frame", exact: true }).click();
  await expect(playhead).toHaveValue("42");
  await page.keyboard.press(".");
  await expect(playhead).toHaveValue("83");
  await page.keyboard.press(",");
  await expect(playhead).toHaveValue("42");
  await page.keyboard.press("]");
  await expect(playhead).toHaveValue("9333");
  await page.keyboard.press("[");
  await expect(playhead).toHaveValue("0");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("combobox", { name: "Preview speed" }).selectOption("1.5");
  await page.getByRole("combobox", { name: "Mark in" }).selectOption("O");
  await expect(page.getByRole("combobox", { name: "Mark out" })).toHaveValue("I");
  await page.getByRole("button", { name: "Back to editor" }).click();
  await addSelectedMediaToProject(page);
  await saveProject(page);
  await openTask(page, "Detection");
  await page.getByText("Advanced", { exact: true }).click();
  await page.getByRole("button", { name: "Speech", exact: true }).click();
  await expect(page.getByLabel("Silence threshold", { exact: false })).toHaveValue("-35");
  await page.getByRole("combobox", { name: "Range padding" }).selectOption("250");
  await openMedia(page);
  await expect(page.locator("video")).toHaveJSProperty("playbackRate", 1.5);
  await expect(page.getByRole("button", { name: "Set in", exact: true })).toHaveAttribute(
    "aria-keyshortcuts",
    "O",
  );
  const timeline = page.getByRole("heading", { name: "Timeline", exact: true });
  await playhead.fill("1000");
  await timeline.press("o");
  await playhead.fill("2000");
  await timeline.press("i");
  await openTask(page, "Cuts");
  await expect(page.getByRole("button", { name: "Select cut 1" })).toContainText("00:01.000");
  await openTask(page, "Detection");
  await page.getByText("Advanced", { exact: true }).click();
  await expect(page.getByRole("combobox", { name: "Range padding" })).toHaveValue("250");
});

test("browser export defaults never silently change a saved project's options", async ({
  page,
}) => {
  let savedOptions: { cutStrategy?: string; filenameTemplate?: string } | undefined;
  page.on("request", (request) => {
    if (
      request.method() !== "PUT" ||
      !/\/api\/v2\/projects\/[^/]+$/.test(new URL(request.url()).pathname)
    )
      return;
    const body = request.postDataJSON() as {
      items: Array<{ exportOptions: { cutStrategy?: string; filenameTemplate?: string } }>;
    };
    savedOptions = body.items[0]?.exportOptions;
  });
  await openMedia(page);
  await setRange(page, 100, 700);
  await saveProject(page);
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("checkbox", { name: "Mute previews" }).check();
  await page.getByRole("button", { name: "Export", exact: true }).click();
  await page.getByLabel("Cut strategy").selectOption("precise_reencode");
  await page
    .getByRole("textbox", { name: "Filename template", exact: true })
    .fill("future-{segment}.{ext}");
  await page.getByRole("button", { name: "Back to editor" }).click();
  await expect(page.getByRole("status", { name: "Project status" })).toHaveText("Saved");
  await expect(page.getByRole("button", { name: "Mute preview", exact: true })).toBeVisible();
  await openTask(page, "Export");
  await expect(page.getByLabel("Processing")).toHaveValue("stream_copy_preferred");
  await expect(page.getByLabel("Filename template")).toHaveValue("{source}-{segment}.{ext}");
  savedOptions = undefined;
  await page.getByRole("button", { name: "Save project from project header", exact: true }).click();
  await expect
    .poll(() => savedOptions)
    .toMatchObject({
      cutStrategy: "stream_copy_preferred",
      filenameTemplate: "{source}-{segment}.{ext}",
    });
  await page.getByRole("button", { name: "Select sintel-trailer.mkv" }).click();
  await expect(page.getByRole("button", { name: "Unmute preview", exact: true })).toBeVisible();
  await openTask(page, "Export");
  await expect(page.getByLabel("Processing")).toHaveValue("precise_reencode");
  await expect(page.getByLabel("Filename template")).toHaveValue("future-{segment}.{ext}");
  await openTask(page, "Export");
  await page.locator(".export-options > summary").click();
  await page.getByText("Advanced naming", { exact: true }).click();
  await page.getByLabel("Filename template").fill("é".repeat(80));
  await expect(page.getByLabel("Filename template")).toHaveValue("é".repeat(80));
  await page.getByLabel("Filename template").fill("é".repeat(81));
  await expect(page.getByLabel("Filename template")).toHaveValue("é".repeat(80));
});

test("unavailable browser storage still permits settings reset and new project", async ({
  page,
}) => {
  await page.addInitScript(() => {
    for (const method of ["getItem", "setItem", "removeItem"] as const) {
      Object.defineProperty(Storage.prototype, method, {
        configurable: true,
        value: () => {
          throw new DOMException("Blocked", "SecurityError");
        },
      });
    }
  });
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  const defaults = page.getByRole("button", { name: "Export", exact: true });
  await defaults.click();
  await page.getByLabel("Filename template").fill("clip-{segment}.{ext}");
  await page.getByLabel("Filename template").fill("x".repeat(161));
  await expect(page.getByLabel("Filename template")).toHaveValue("x".repeat(160));
  await page.getByRole("button", { name: "General" }).click();
  await page.getByRole("button", { name: "Reset browser preferences" }).click();
  await defaults.click();
  await expect(page.getByLabel("Filename template")).toHaveValue("{source}-{segment}.{ext}");
  await page.getByRole("button", { name: "Back to editor" }).click();
  await newProject(page);
  await expect(page.getByRole("status", { name: "Project status" })).toContainText("Not saved yet");
  expect(errors).toEqual([]);
});

test("narrow drawers keep focus out of the editor until dismissed", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/");
  const media = page.getByRole("dialog", { name: "Media workspace" });
  const timeline = page.locator("#timeline-heading");
  const closeMedia = media.getByRole("button", { name: "Close media library" });
  await expect(closeMedia).toBeFocused();
  await expect(page.locator("body")).toHaveCSS("overflow", "hidden");
  await timeline.evaluate((heading: HTMLElement) => heading.focus());
  await expect(closeMedia).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(media.locator(":focus")).toBeVisible();

  const menu = media.getByRole("button", { name: "Project menu" });
  await menu.click();
  await page.getByRole("menuitem", { name: "Project tools" }).click();
  await expect(page.getByRole("button", { name: "Close project tools" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(menu).toBeFocused();
  await expect(media).toBeVisible();

  await page.keyboard.press("Escape");
  await expect(media).toBeHidden();
  await expect(page.locator("body")).toHaveCSS("overflow", "auto");
  const showMedia = page.getByRole("button", { name: "Show media library" });
  await expect(showMedia).toBeFocused();
  const settings = page.getByRole("button", { name: "Settings", exact: true });
  await settings.click();
  await page.getByRole("button", { name: "Back to editor" }).click();
  await expect(settings).toBeFocused();

  const showTasks = page.getByRole("button", { name: "Show editing tools" });
  await showTasks.click();
  const tasks = page.getByRole("dialog", { name: "Segments and workspace tasks" });
  await expect(tasks.locator(":focus")).toBeVisible();
  await timeline.evaluate((heading: HTMLElement) => heading.focus());
  await expect(tasks.locator(":focus")).toBeVisible();
  await tasks.getByRole("button", { name: "Close editing tools" }).click();
  await expect(tasks).toBeHidden();
  await expect(showTasks).toBeFocused();

  await showMedia.click();
  await expect(media).toBeVisible();
  await page.setViewportSize({ width: 1280, height: 844 });
  await expect(media).toBeHidden();
  await expect(page.getByRole("complementary", { name: "Media workspace" })).toBeVisible();
  await timeline.focus();
  await expect(timeline).toBeFocused();
});

test("desktop panel resize ignores other pointers and rolls back on cancellation", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1280, height: 844 });
  await page.goto("/");
  const separator = page.getByRole("separator", { name: "Resize media panel" });
  const box = (await separator.boundingBox())!;
  const x = box.x + box.width / 2;
  const y = box.y + box.height / 2;
  const initial = (await separator.getAttribute("aria-valuenow"))!;

  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 20, y);
  const resized = String(Number(initial) + 20);
  await expect(separator).toHaveAttribute("aria-valuenow", resized);
  await separator.dispatchEvent("pointermove", { pointerId: 99, clientX: x, bubbles: true });
  await separator.dispatchEvent("pointerup", { pointerId: 99, bubbles: true });
  await expect(separator).toHaveAttribute("aria-valuenow", resized);
  await page.keyboard.press("Escape");
  await expect(separator).toHaveAttribute("aria-valuenow", initial);
  await page.mouse.up();
  await expect(separator).toHaveAttribute("aria-valuenow", initial);

  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x + 20, y);
  await page.mouse.up();
  await expect(separator).toHaveAttribute("aria-valuenow", resized);
  await expect(separator).toBeFocused();
});

test("full-screen settings show one section and keep drafts across navigation and resize", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  const settings = page.getByRole("region", { name: "Settings", exact: true });
  await expect(settings).toBeVisible();
  for (const selector of [".settings-heading", ".settings-status"]) {
    await expect(settings.locator(selector)).toHaveCSS("width", "1920px");
  }
  const pane = (await settings.locator(".settings-content").boundingBox())!;
  expect(pane.x + pane.width).toBe(1920);
  const nav = settings.getByRole("navigation", { name: "Settings sections" });
  const active = nav.locator("[aria-current=true]");
  await expect(active).toHaveText("General");
  await expect(settings.getByRole("combobox", { name: "Theme" })).toBeVisible();
  await expect(settings.getByRole("region")).toHaveCount(1);
  await nav.getByRole("button", { name: "MCP access" }).press("Enter");
  await expect(active).toHaveText("MCP access");
  const draft = settings.getByRole("textbox", { name: "Credential name" });
  await draft.fill("Editing workstation");
  await nav.getByRole("button", { name: "Server" }).click();
  await expect(draft).toBeHidden();
  await expect(settings.getByLabel("Export concurrency", { exact: true })).toBeInViewport();

  await page.setViewportSize({ width: 390, height: 844 });
  const select = settings.getByRole("combobox", { name: "Go to settings section" });
  await expect(select).toHaveValue("processing");
  await expect(nav).toBeHidden();
  for (const label of ["Media library", "Destinations", "Diagnostics", "MCP access"]) {
    await select.selectOption({ label });
    await expect(settings.getByRole("heading", { name: label, exact: true })).toBeInViewport();
    await expect(settings.getByRole("region")).toHaveCount(1);
  }
  await expect(draft).toHaveValue("Editing workstation");
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(active).toHaveText("MCP access");
  await expect(draft).toHaveValue("Editing workstation");
});

test("processing limits round-trip counts, seconds and megabytes", async ({ page }) => {
  const open = async () => {
    await page.goto("/");
    await page.getByRole("button", { name: "Settings", exact: true }).click();
    await page.getByRole("button", { name: "Server", exact: true }).click();
  };
  await open();
  const fields = [
    ["Media scan depth limit", "11", "mediaMaxDepth", 11],
    ["Preview grid (seconds)", "0.75", "previewGridMs", 750],
    ["Disposable cache size (MB)", "256", "cacheMaxBytes", 256_000_000],
  ] as const;
  for (const [label, value, key, expected] of fields) {
    const field = page.getByLabel(label, { exact: true });
    const saved = page.waitForResponse(
      (r) => r.url().endsWith("/api/v2/settings") && r.request().method() === "PUT",
    );
    await field.fill(value);
    await field.blur();
    const response = await saved;
    expect(response.ok()).toBe(true);
    expect(await response.json()).toMatchObject({ settings: { [key]: expected } });
  }
  await open();
  for (const [label, value] of fields)
    await expect(page.getByLabel(label, { exact: true })).toHaveValue(value);
});

test("leaving settings after narrowing the editor focuses the media toggle", async ({ page }) => {
  await openMedia(page);
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole("combobox", { name: "Go to settings section" })).toBeVisible();
  await page.getByRole("button", { name: "Back to editor" }).click();
  await expect(page.getByRole("button", { name: "Show media library" })).toBeFocused();
});

test("settings fit at 320px and return focus to the opener", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 844 });
  await page.goto("/");
  const settings = page.getByRole("button", { name: "Settings", exact: true });
  await settings.click();
  const back = page.getByRole("button", { name: "Back to editor" });
  await expect(back).toBeFocused();
  const jump = page.getByRole("combobox", { name: "Go to settings section" });
  await jump.selectOption("mcp");
  await expect(page.getByRole("heading", { name: "MCP access" })).toBeFocused();
  await expect(page.getByText(/Unattended exports still require/)).toBeVisible();
  await jump.selectOption("processing");
  await expect(page.getByLabel("Export concurrency", { exact: true })).toBeVisible();
  for (const selector of [".settings-view", ".settings-content"]) {
    const overflow = await page.locator(selector).evaluate((el) => el.scrollWidth - el.clientWidth);
    expect(overflow).toBeLessThanOrEqual(1);
  }
  await back.click();
  await expect(settings).toBeFocused();
});

test("reports when the browser has no fullscreen API", async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(HTMLVideoElement.prototype, "requestFullscreen", { value: undefined });
  });
  await openMedia(page);
  await page.getByRole("button", { name: "Fullscreen" }).click();
  await expect(page.getByRole("alert")).toContainText("Fullscreen is unavailable");
});

test("a marker at the start of the ruler is reachable through the rounded surface", async ({
  page,
}) => {
  await openMedia(page);
  await page.getByLabel("Timeline playhead").fill("0");
  await page.getByRole("button", { name: "Set in" }).click();
  const marker = page.locator(".timeline-in");
  await expect(marker).toBeVisible();
  expect(
    await marker.evaluate((el) => {
      const { left, top, width } = el.getBoundingClientRect();
      return document.elementFromPoint(left + width / 2 + 1, top + 1) === el;
    }),
  ).toBe(true);
});

test("keeps the editor in view across phone, landscape and tablet sizes", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 568 });
  await openMedia(page);
  await setRange(page, 32000, 37000);
  for (const [width, height] of [
    [320, 568],
    [390, 844],
    [480, 320],
    [568, 320],
    [844, 390],
    [1024, 768],
    [1366, 768],
    [390, 844],
  ] as const) {
    await page.setViewportSize({ width, height });
    await expect(page.getByRole("button", { name: "Show media library" })).toHaveCount(
      width <= 1049 ? 1 : 0,
    );
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Set out" })).toBeInViewport({ ratio: 1 });
    await expect(page.getByRole("img", { name: "Waveform lane" })).toBeInViewport({ ratio: 1 });
    const size = await page.evaluate(() => [
      document.documentElement.scrollWidth,
      document.documentElement.scrollHeight,
    ]);
    expect(size).toEqual([width, height]);
  }
  await page.getByRole("button", { name: "Fit selected cut" }).click();
  for (const width of [390, 1366, 390]) {
    await page.setViewportSize({ width, height: 844 });
    for (const edge of ["start", "end"]) {
      await expect(page.getByRole("slider", { name: `Resize cut 1 ${edge}` })).toBeInViewport();
    }
  }
  const exportButton = page.getByRole("button", { name: "Export", exact: true });
  await exportButton.click();
  await expect(page.getByRole("tab", { name: "Export" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(exportButton).toBeFocused();
});

test("keeps motion reduced and overflow local at a narrow viewport", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.setViewportSize({ width: 390, height: 844 });
  await openMedia(page);

  await expect(page.getByRole("button", { name: "Play preview" })).toHaveCSS(
    "transition-duration",
    "0s",
  );
  await setRange(page, 100, 700);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  const range = page.getByRole("status", { name: "Cut range" });
  await expect(range).toContainText("In marker 00:00.100. Out marker 00:00.700.");
  const readout = page.getByRole("button", { name: /Cut 1 of 1/ });
  await expect(readout).toContainText("00:00.100 – 00:00.700");
  await setRange(page, 1200, 2300);
  await expect(page.getByRole("button", { name: "Cuts (2)" })).toBeVisible();
  const selected = page.getByRole("button", { name: /Cut 2 of 2/ });
  await selected.click();
  await expect(page.getByRole("tab", { name: "Cuts" })).toBeFocused();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  await expect(page.locator(".cut-inspector")).toHaveCount(1);
  await expect(page.getByRole("button", { name: "Remove cut 2" })).toBeVisible();
  await expect(page.getByLabel("Label cut 2")).toBeVisible();
  await page.getByRole("button", { name: "Close editing tools" }).click();
  await expect(selected).toBeFocused();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  const timelineOverflow = await page.locator(".timeline-scroll").evaluate((element) => ({
    client: element.clientWidth,
    scroll: element.scrollWidth,
  }));
  expect(timelineOverflow.scroll).toBeLessThanOrEqual(timelineOverflow.client + 1);
  await page.evaluate(() =>
    globalThis.dispatchEvent(new CustomEvent("timeline-zoom", { detail: 2 })),
  );
  await expect
    .poll(() =>
      page
        .locator(".timeline-scroll")
        .evaluate((element) => element.scrollWidth > element.clientWidth),
    )
    .toBe(true);
});
