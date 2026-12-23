import type * as EffectApiTypes from "../src/generated/effect-api";
import { execFile } from "node:child_process";
import { readFile } from "node:fs/promises";
import { createServer, request as proxyRequest } from "node:http";
import { promisify } from "node:util";
import type { Locator, Page, TestInfo } from "@playwright/test";
import { expect, test } from "./fixtures";
import { addMediaWithSegments, addSegment, saveProject } from "./actions";
const run = promisify(execFile);

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

async function openExport(page: Page) {
  const taskToggle = page.getByRole("button", { name: /editing tools/ }).first();
  if ((await taskToggle.getAttribute("aria-expanded")) === "false") await taskToggle.click();
  await page.getByRole("tab", { name: "Export", exact: true }).click();
  await expect(page.getByRole("button", { name: "Create clips" })).toBeVisible();
  await page.locator(".export-options > summary").click();
}

async function createClips(page: Page, jobCount: number) {
  const create = page.getByRole("button", { name: "Create clips" });
  await expect(create).toBeEnabled();
  const submitted = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      /\/api\/v2\/projects\/[^/]+\/exports$/.test(new URL(response.url()).pathname),
  );
  await create.click();
  const response = await submitted;
  expect(response.status()).toBe(202);
  const submission = (await response.json()) as EffectApiTypes.BatchExportSubmission;
  expect(submission.jobs).toHaveLength(jobCount);
  await expect(create).toBeFocused();
  await page.getByRole("button", { name: "View job", exact: true }).press("Enter");
  const batch = page.getByRole("article", { name: "Export batch 1", exact: true });
  await expect(batch.locator(":scope > details > summary")).toBeFocused();
  await expect(
    batch.locator(".export-job-card").getByText("succeeded", { exact: true }),
  ).toHaveCount(jobCount, {
    timeout: 120_000,
  });
  return batch;
}

async function downloadAndProbe(
  page: Page,
  button: Locator,
  testInfo: TestInfo,
  filename: string,
  expected: { format: RegExp; durationSeconds: number; toleranceSeconds: number; audio: boolean },
) {
  const downloadPromise = page.waitForEvent("download");
  await button.click();
  await expect(button).toBeFocused();
  const download = await downloadPromise;
  const path = testInfo.outputPath(filename);
  await download.saveAs(path);
  const { stdout } = await run("ffprobe", [
    "-v",
    "error",
    "-show_entries",
    "format=duration,format_name:stream=codec_type,codec_name",
    "-of",
    "json",
    path,
  ]);
  const probe = JSON.parse(stdout) as {
    format?: { duration?: string; format_name?: string };
    streams?: { codec_type: string; codec_name: string }[];
  };
  const duration = Number(probe.format?.duration);
  expect(duration).toBeGreaterThan(0);
  expect(Math.abs(duration - expected.durationSeconds)).toBeLessThanOrEqual(
    expected.toleranceSeconds,
  );
  expect(probe.format?.format_name).toMatch(expected.format);
  expect(probe.streams?.find((stream) => stream.codec_type === "video")?.codec_name).toBe("h264");
  if (expected.audio)
    expect(probe.streams?.find((stream) => stream.codec_type === "audio")?.codec_name).toBe("aac");
  expect(probe.streams?.map((stream) => stream.codec_type).sort()).toEqual(
    expected.audio ? ["audio", "video"] : ["video"],
  );
}

function zipEntryNames(archive: Buffer): string[] {
  const endOffset = archive.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  expect(endOffset).toBeGreaterThanOrEqual(0);
  const entriesOnDisk = archive.readUInt16LE(endOffset + 8);
  const entryCount = archive.readUInt16LE(endOffset + 10);
  expect(entriesOnDisk).toBe(entryCount);
  const centralSize = archive.readUInt32LE(endOffset + 12);
  const centralOffset = archive.readUInt32LE(endOffset + 16);
  const centralEnd = centralOffset + centralSize;
  expect(centralEnd).toBeLessThanOrEqual(endOffset);

  const names: string[] = [];
  let offset = centralOffset;
  for (let index = 0; index < entryCount; index++) {
    expect(archive.readUInt32LE(offset)).toBe(0x02014b50);
    const nameLength = archive.readUInt16LE(offset + 28);
    const extraLength = archive.readUInt16LE(offset + 30);
    const commentLength = archive.readUInt16LE(offset + 32);
    names.push(archive.toString("utf8", offset + 46, offset + 46 + nameLength));
    offset += 46 + nameLength + extraLength + commentLength;
  }
  expect(offset).toBe(centralEnd);
  return names;
}

async function downloadBatch(page: Page, batch: Locator, testInfo: TestInfo) {
  const downloadPromise = page.waitForEvent("download");
  await batch.getByRole("button", { name: "Download all clips" }).first().click();
  const download = await downloadPromise;
  expect(download.suggestedFilename()).toBe("videocutlist-clips.zip");
  const path = testInfo.outputPath(download.suggestedFilename());
  await download.saveAs(path);
  const archive = await readFile(path);
  expect(archive.length).toBeGreaterThan(1_000);
  expect(archive.subarray(0, 2).toString()).toBe("PK");
  const entries = zipEntryNames(archive);
  const expectedNames = await batch.locator(".export-output-list code").allTextContents();
  expect(entries).toHaveLength(4);
  expect(expectedNames).toHaveLength(4);
  expect([...entries].sort()).toEqual([...expectedNames].sort());
}

test("registers the accepted batch after the output arrangement changes", async ({ page }) => {
  const post = /\/api\/v2\/projects\/[^/]+\/exports$/;
  const accepted = deferred<EffectApiTypes.BatchExportSubmission>();
  const response = deferred<void>();
  await page.route(post, async (route) => {
    const upstream = await route.fetch();
    expect(upstream.status()).toBe(202);
    accepted.resolve((await upstream.json()) as EffectApiTypes.BatchExportSubmission);
    await response.promise;
    await route.fulfill({ response: upstream });
  });
  try {
    await page.goto("/");
    await addMediaWithSegments(page, "sintel-trailer.mp4");
    await openExport(page);
    const arrangement = page.getByLabel("Output arrangement");
    await arrangement.selectOption("merge");
    await page.getByLabel("What to export").selectOption("gaps");
    await page.getByLabel("Processing").selectOption("precise_reencode");
    await page.locator(".queue-footer > summary").click();
    await page.getByRole("button", { name: "Create clips" }).click();
    const { batchId } = await accepted.promise;
    const listed = page.waitForResponse((result) => /\/api\/v2\/batches\?/.test(result.url()));
    await page.getByRole("button", { name: "Refresh export queue" }).click();
    const { items } = (await (await listed).json()) as { items: EffectApiTypes.Batch[] };
    expect(items.find((batch) => batch.batchId === batchId)?.state).toBe("running");
    const cancel = page.getByRole("button", { name: "Cancel export", exact: true });
    await expect(cancel).toBeVisible();
    await arrangement.selectOption("separate");
    const status = page.getByRole("status", { name: "Export status" });
    await expect(status).toHaveText("Creating clips…");
    response.resolve();
    await expect(status).toBeEmpty();
    await expect(cancel).toHaveCount(0);
    const batch = page.getByRole("article", { name: "Export batch 1", exact: true });
    await expect(batch.getByText("1 job · 1 output published")).toBeVisible({ timeout: 120_000 });
  } finally {
    response.resolve();
  }
});

test("downloads with path prefixes while the batch moves into History", async ({
  page,
  context,
  app,
}, testInfo) => {
  const paths: string[] = [];
  const downloadResponse = deferred<void>();
  const requestedDownload = deferred<void>();
  const outputPath = /^\/backend\/media\/v2\/jobs\/[^/]+\/outputs\/0$/;
  const proxy = createServer((request, response) => {
    const requestPath = request.url ?? "/";
    paths.push(requestPath);
    const path = requestPath.replace(/^\/backend\//, "/");
    if (!path.startsWith("/") || path.startsWith("//") || path.includes("\\")) {
      response.writeHead(400).end();
      return;
    }
    const upstream = proxyRequest(
      app.baseURL,
      {
        path,
        method: request.method,
        headers: request.headers,
      },
      (incoming) => {
        response.on("close", () => incoming.destroy());
        const forward = () => {
          if (response.destroyed) return;
          response.writeHead(incoming.statusCode ?? 502, incoming.headers);
          incoming.pipe(response);
        };
        if (outputPath.test(requestPath)) {
          requestedDownload.resolve();
          downloadResponse.promise
            .then(forward, () => incoming.destroy())
            .catch(() => response.destroy());
        } else forward();
      },
    );
    upstream.on("error", () => {
      response.writeHead(502);
      response.end();
    });
    request.pipe(upstream);
  });
  await new Promise<void>((resolve) => proxy.listen(0, "127.0.0.1", resolve));
  try {
    const address = proxy.address();
    if (!address || typeof address === "string") throw new Error("Proxy did not bind a port");
    const frontend = `http://127.0.0.1:${address.port}`;
    const invalid = await page.request.get(`${frontend}/backend//example.invalid/`);
    expect(invalid.status()).toBe(400);
    await context.addInitScript(
      ({ frontend, token }) => {
        window.VIDEOCUTLIST_CONFIG = {
          serverBaseUrl: `${frontend}/backend`,
          authentication: { type: "bearer", token },
        };
      },
      { frontend, token: app.token },
    );
    await page.goto(frontend);
    await addMediaWithSegments(page, "sintel-trailer.mp4");
    await saveProject(page);
    await openExport(page);
    await page.getByLabel("Output arrangement").selectOption("merge");
    await page.getByLabel("Output container").selectOption("mp4");
    await page.getByLabel("Processing").selectOption("precise_reencode");
    const batch = await createClips(page, 1);
    const download = downloadAndProbe(
      page,
      batch.getByRole("button", { name: "Download output 1" }).first(),
      testInfo,
      "prefixed-download.mp4",
      {
        format: /mp4/,
        durationSeconds: 4,
        toleranceSeconds: 1.5,
        audio: true,
      },
    );
    const oldBatch = page.locator('article[aria-label="Export batch 2"]');
    try {
      await requestedDownload.promise;
      await page.getByLabel("Output arrangement").selectOption("separate");
      await page.getByRole("button", { name: "Create clips" }).click();
      const history = page.getByRole("button", { name: "History", exact: true });
      await expect(history).toBeVisible({ timeout: 120_000 });
      await expect(oldBatch).toBeHidden();
      await history.click();
      const cancelDownload = oldBatch
        .getByRole("button", { name: "Cancel download", exact: true })
        .first();
      await expect(cancelDownload).toBeVisible();
      await cancelDownload.focus();
    } finally {
      downloadResponse.resolve();
      await download;
    }
    await expect(oldBatch.getByRole("button", { name: "Download output 1" }).first()).toBeFocused();
    expect(paths.some((path) => path.startsWith("/download-sw.js?"))).toBe(true);
    expect(paths.some((path) => outputPath.test(path))).toBe(true);
    expect(paths.some((path) => path.startsWith("/backend/download-sw.js"))).toBe(false);
  } finally {
    proxy.closeAllConnections();
    await new Promise<void>((resolve, reject) =>
      proxy.close((error) => (error ? reject(error) : resolve())),
    );
  }
});

test("pages older exports and disables expired downloads", async ({ page }) => {
  await page.route("**/api/v2/batches?*", (route) => {
    const older = new URL(route.request().url()).searchParams.get("cursor") === "previous";
    const id = older ? "oldhistory123456" : "newhistory123456";
    const now = new Date().toISOString();
    const job = {
      id: "j_" + id,
      type: "export",
      state: "succeeded",
      revision: 2,
      createdAt: now,
      updatedAt: now,
      result: {
        outputName: "sample.mkv",
        sizeBytes: 100,
        destinationKind: "download",
        retainUntil: new Date(Date.now() + (older ? -5000 : 60000)).toISOString(),
      },
    };
    return route.fulfill({
      json: {
        items: [{ batchId: "b_" + id, state: "succeeded", progress: 1, jobs: [job] }],
        nextCursor: older ? null : "previous",
      },
    });
  });
  await page.goto("/");
  await page.locator(".queue-footer > summary").click();
  await expect(page.getByText(/Download expires/)).toBeVisible();
  const more = page.getByRole("button", { name: "Load older exports" });
  await more.click();
  await expect(more).toHaveCount(0);
  const expired = page.getByRole("article", { name: "Export batch 2", exact: true });
  await expect(expired).toContainText("Download expired");
  await expired.locator(":scope > details > summary").click();
  await expect(expired.getByRole("button", { name: /Download output/ })).toHaveCount(0);
});

test("export presets persist and keep the destination separate", async ({ page }) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  await openExport(page);
  const presets = page.getByText("Export presets", { exact: true });
  await presets.click();
  await page.getByLabel("Output container").selectOption("mp4");
  await page.getByLabel("Output arrangement").selectOption("merge");
  await page.getByLabel("Preset name").fill("Screen");
  await page.getByRole("button", { name: "Save preset" }).click();
  const apply = page.getByRole("button", { name: "Apply Screen" });
  await expect(apply).toBeVisible();
  await page.reload();
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  await openExport(page);
  await presets.click();
  await page.getByLabel("Output container").selectOption("mov");
  const folder = await page.getByLabel("Destination", { exact: true }).inputValue();
  await apply.click();
  await expect(page.getByLabel("Output container")).toHaveValue("mp4");
  await expect(page.getByLabel("Output arrangement")).toHaveValue("merge");
  await expect(page.getByLabel("Destination", { exact: true })).toHaveValue(folder);
  await page.getByRole("button", { name: "Remove preset Screen" }).click();
  await expect(apply).toHaveCount(0);
});

for (const target of ["batch", "job"] as const) {
  test(`interrupted ${target} cancellation restores running exports`, async ({ page }) => {
    const now = new Date().toISOString();
    const job = {
      id: "j_regression123456",
      type: "export",
      state: "running",
      revision: 1,
      createdAt: now,
      updatedAt: now,
    };
    const batch = {
      batchId: "b_regression123456",
      state: "running",
      progress: 0.25,
      jobs: [job],
    };
    const staleBatch = {
      ...batch,
      state: "failed",
      jobs: batch.jobs.map((job) => ({ ...job, state: "failed" })),
    };
    await page.route("**/api/v2/batches?*", (route) =>
      route.fulfill({ json: { items: [batch], nextCursor: null } }),
    );
    await page.route("**/api/v2/batches/*/events", (route) =>
      route.fulfill({
        contentType: "text/event-stream",
        body: (job.revision > 2 ? [staleBatch, batch] : [batch])
          .map((snapshot) => `event: snapshot\ndata: ${JSON.stringify(snapshot)}\n\n`)
          .join(""),
      }),
    );
    let releaseCancellation = () => {};
    const held = new Promise<void>((resolve) => {
      releaseCancellation = resolve;
    });
    let cancellationRequests = 0;
    await page.route(`**/api/v2/${target === "batch" ? "batches" : "jobs"}/*`, async (route) => {
      if (route.request().method() !== "DELETE") return route.fallback();
      cancellationRequests += 1;
      await held;
      await route.abort();
    });
    try {
      await page.goto("/");
      await addMediaWithSegments(page, "sintel-trailer.mp4");
      await page.locator(".queue-footer > summary").click();
      const card = page.getByRole("article", { name: "Export batch 1", exact: true });
      await card.locator(":scope > details > summary").click();
      const cancel = card.getByRole("button", { name: `Cancel ${target}`, exact: true });
      await expect(cancel).toBeVisible();
      await cancel.click();
      await expect.poll(() => cancellationRequests).toBe(1);
      await expect(card.getByText("cancelled", { exact: true })).not.toHaveCount(0);
      await page.getByLabel("Timeline playhead").fill("2000");
      await page.getByRole("button", { name: "Set in", exact: true }).click();
      await expect(cancel).toBeVisible();
      await expect(card.getByText("cancelled", { exact: true })).toHaveCount(0);
      await expect(card.getByText("running", { exact: true })).toHaveCount(2);
      batch.progress = 0.5;
      job.revision = 2;
      const progress = card.getByRole("progressbar", { name: "Export batch 1 progress" });
      await expect(progress).toHaveAttribute("value", "50");
      // A terminal snapshot with older job revisions must not stop observation.
      batch.progress = 0.75;
      job.revision = 3;
      await expect(progress).toHaveAttribute("value", "75");
    } finally {
      releaseCancellation();
    }
  });
}

test("creates, downloads, and verifies selected real-media export scenarios", async ({
  page,
  request,
  app,
}, testInfo) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  await addMediaWithSegments(page, "sintel-trailer.mkv");
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);

  let saveRequests = 0;
  page.on("request", (request) => {
    if (
      request.method() === "PUT" &&
      /\/api\/v2\/projects\/[^/]+$/.test(new URL(request.url()).pathname)
    )
      saveRequests += 1;
  });
  await page.getByRole("button", { name: "Project menu", exact: true }).click();
  await page.getByRole("menuitem", { name: "Project tools", exact: true }).click();
  const projectName = page.getByLabel("Project name");
  await projectName.fill(" ");
  await page.getByRole("button", { name: "Save project", exact: true }).click();
  await expect(
    page
      .getByRole("dialog", { name: "Project tools" })
      .getByRole("status")
      .filter({ hasText: "Project name is required." }),
  ).toBeVisible();
  expect(saveRequests).toBe(0);
  await projectName.fill("Real media exports");

  const savedResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "PUT" &&
      /\/api\/v2\/projects\/[^/]+$/.test(new URL(response.url()).pathname),
  );
  await page.getByRole("button", { name: "Save project", exact: true }).click();
  const response = await savedResponse;
  expect(response.status()).toBe(200);
  await expect(page.getByText("Saved", { exact: true })).toBeVisible();
  const saved = (await response.json()) as EffectApiTypes.Project;
  expect(saved.items).toHaveLength(2);

  await page.getByRole("button", { name: "Close project tools", exact: true }).click();
  await openExport(page);

  await page.getByRole("radio", { name: "Selected videos" }).check();
  await page.getByRole("button", { name: "Select none" }).click();
  await expect(page.getByRole("button", { name: "Create clips" })).toBeDisabled();
  await page.getByRole("button", { name: "Select all" }).click();
  await page.getByLabel("Output arrangement").selectOption("separate");
  await page.getByLabel("Output container").selectOption("mp4");
  await page.getByLabel("What to export").selectOption("segments");
  await page.getByLabel("Processing").selectOption("stream_copy_preferred");
  await page.getByLabel("Destination", { exact: true }).selectOption("download");
  await page.getByText("Advanced naming", { exact: true }).click();
  await page.getByLabel("Filename template").fill("ui-{source}-{segment}.{ext}");
  const previews = page.getByRole("list", { name: "Filename previews" }).getByRole("listitem");
  await expect(previews).toHaveCount(4);
  await expect(previews.filter({ hasText: "ui-" })).toHaveCount(2);
  await expect(page.locator(".export-track-fieldset > summary")).toHaveText("Tracks (auto)");
  const separateBatch = await createClips(page, 2);
  await expect(separateBatch).toContainText("MP4");
  await expect(separateBatch).toContainText("Downloads");
  await expect(
    separateBatch.locator(".export-output-list code").filter({ hasText: "ui-" }),
  ).toHaveCount(2);
  await expect(separateBatch.getByRole("button", { name: /Download output/ })).toHaveCount(4);
  await downloadAndProbe(
    page,
    separateBatch.getByRole("button", { name: "Download output 1" }).first(),
    testInfo,
    "separate-fast-copy.mp4",
    { format: /mp4/, durationSeconds: 2, toleranceSeconds: 1.5, audio: true },
  );
  await downloadBatch(page, separateBatch, testInfo);

  const persistedResponse = await request.get(`/api/v2/projects/${saved.id}`, {
    headers: { Authorization: `Bearer ${app.token}` },
  });
  expect(persistedResponse.status()).toBe(200);
  const persisted = (await persistedResponse.json()) as EffectApiTypes.Project;
  expect(persisted.items).toHaveLength(2);
  expect(persisted.items.every((item) => item.segments.length === 2)).toBe(true);
});

test("downloads video-only merged MOV gaps with explicit tracks and precise encoding", async ({
  page,
}, testInfo) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  await saveProject(page);
  await openExport(page);
  await page.getByLabel("Output arrangement").selectOption("merge");
  await page.getByLabel("Output container").selectOption("mov");
  const gapDuration =
    Number(await page.getByLabel("Timeline playhead").getAttribute("max")) / 1000 - 4;
  await page.getByLabel("What to export").selectOption("gaps");
  await page.getByLabel("Processing").selectOption("precise_reencode");
  await page.locator(".export-track-fieldset > summary").click();
  const audio = page.getByRole("checkbox", { name: "Audio: aac" });
  await audio.uncheck();
  await audio.check();
  await expect(page.locator(".export-track-fieldset > summary")).toHaveText("Tracks (custom)");
  await audio.uncheck();
  await expect(audio).not.toBeChecked();
  const videoOnlyBatch = await createClips(page, 1);
  await expect(videoOnlyBatch).toContainText("MOV");
  await downloadAndProbe(
    page,
    videoOnlyBatch.locator(".export-job-card").getByRole("button", { name: "Download output 1" }),
    testInfo,
    "video-only-gaps.mov",
    { format: /mov/, durationSeconds: gapDuration, toleranceSeconds: 0.15, audio: false },
  );
  await page.getByRole("button", { name: "Use automatic tracks" }).click();
  await expect(page.locator(".export-track-fieldset > summary")).toHaveText("Tracks (auto)");
});

test("downloads a probed merged MKV using hybrid smart cut", async ({ page }, testInfo) => {
  await page.goto("/");
  await page.getByRole("button", { name: "Select sintel-trailer.mkv" }).click();

  await addSegment(page, 1_000, 11_000);
  await addSegment(page, 13_000, 23_000, true);
  await saveProject(page);
  await openExport(page);
  await page.getByLabel("Output arrangement").selectOption("merge");
  await page.getByLabel("Output container").selectOption("mkv");
  await page.getByLabel("What to export").selectOption("segments");
  await page.getByLabel("Processing").selectOption("hybrid_smart_cut");
  const hybridBatch = await createClips(page, 1);
  await expect(hybridBatch).toContainText("MKV");
  await downloadAndProbe(
    page,
    hybridBatch.locator(".export-job-card").getByRole("button", { name: "Download output 1" }),
    testInfo,
    "hybrid-smart-cut.mkv",

    { format: /matroska/, durationSeconds: 20, toleranceSeconds: 0.5, audio: true },
  );
});
