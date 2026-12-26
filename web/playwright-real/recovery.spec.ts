import type { Page } from "@playwright/test";
import { Schema } from "effect";
import { Media, Project } from "../src/generated/effect-api";
import { authenticationRequiredEvent } from "../src/api";
import { recoverySchema } from "../src/features/projects/lifecycle";
import {
  addMediaWithSegments,
  newProject,
  openProjectControls,
  saveProject,
  waitForProjectSave,
} from "./actions";
import { expect, test } from "./fixtures";

const recoveryKey = "videocutlist.project-recovery.v1";
const draftPrefix = `${recoveryKey}.draft.`;

async function seedRecovery(page: Page, projectId?: string) {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const project = await saveProject(page);
  const recovery = {
    version: 1,
    projectId: projectId ?? project.id,
    revision: project.revision,
    schemaVersion: 2,
    name: project.name,
    items: project.items,
    savedAt: Date.now(),
  };
  await page.evaluate(
    ({ key, recovery }) => {
      for (const stored of Object.keys(localStorage))
        if (stored.startsWith(key)) localStorage.removeItem(stored);
      localStorage.setItem(key, JSON.stringify(recovery));
    },
    { key: recoveryKey, recovery },
  );
  await page.reload();
  await expect(
    page.getByRole("button", { name: "Recover local edits", exact: true }),
  ).toBeVisible();
  return recovery;
}

function pauseAutosave(tab: Page) {
  return tab.route("**/api/v2/projects/*", (route) =>
    route.request().method() === "PUT" ? route.abort() : route.fallback(),
  );
}

async function renameProject(page: Page, name: string) {
  await openProjectControls(page);
  await page.getByRole("button", { name: "Project menu", exact: true }).click();
  await page.getByRole("menuitem", { name: "Project tools", exact: true }).click();
  await page.getByLabel("Project name", { exact: true }).fill(name);
  await page.getByRole("button", { name: "Close project tools", exact: true }).click();
}

async function storedDrafts(page: Page) {
  const raw = await page.evaluate(
    (prefix) =>
      Object.keys(localStorage)
        .filter((key) => key.startsWith(prefix))
        .map((key) => localStorage.getItem(key)!),
    draftPrefix,
  );
  return raw
    .map((value) => Schema.decodeUnknownSync(Schema.fromJsonString(recoverySchema))(value))
    .filter((value) => value !== null);
}

test("a missing project pauses autosave but keeps later edits for a new project", async ({
  page,
}) => {
  await page.clock.install();
  const missing = await seedRecovery(page, "p_missing_project");
  await page.getByRole("button", { name: "Recover local edits" }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  let updates = 0;
  page.on("request", (request) => {
    if (request.method() === "PUT" && request.url().endsWith("/projects/" + missing.projectId))
      updates++;
  });
  await page.route(
    `**/api/v2/projects/${missing.projectId}`,
    async (route) => {
      const response = await route.fetch();
      await page.getByRole("button", { name: /^Select sintel-trailer\.mkv/ }).click();
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  const failed = waitForProjectSave(page);
  await renameProject(page, "Recovered project");
  expect((await failed).status()).toBe(404);
  await expect(page.getByRole("alert")).toContainText("Project not found");
  await expect(page.getByRole("button", { name: "Retry save" })).toBeVisible();
  await renameProject(page, "Latest local edit");
  await page.clock.fastForward(1500);
  await expect.poll(() => storedDrafts(page)).toMatchObject([{ name: "Latest local edit" }]);
  const saving = waitForProjectSave(page);
  await page.getByRole("button", { name: "Save as new project" }).click();
  const copy = Schema.decodeUnknownSync(Project)(await (await saving).json());
  expect(updates).toBe(1);
  expect(copy.id).not.toBe(missing.projectId);
  expect(copy.name).toBe("Latest local edit");
  expect(copy.items[0]?.segments).toEqual(missing.items[0]?.segments);
  await expect(page.getByRole("status", { name: "Project status" })).toHaveText("Saved");
  await expect.poll(() => storedDrafts(page)).toEqual([]);
});

test("losing a committed save response preserves newer edits and the original revision", async ({
  page,
  app,
}) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const saved = await saveProject(page);
  const path = "/api/v2/projects/" + saved.id;
  await page.route(
    path,
    async (route) => {
      const response = await route.fetch();
      expect(response.status()).toBe(200);
      await route.abort("connectionreset");
    },
    { times: 1 },
  );
  await renameProject(page, "Committed without response");
  await expect(page.getByRole("button", { name: "Retry save" })).toBeVisible();
  const conflict = waitForProjectSave(page);
  await renameProject(page, "Later edits");
  expect((await conflict).status()).toBe(409);
  await expect
    .poll(() => storedDrafts(page))
    .toMatchObject([{ projectId: saved.id, revision: saved.revision, name: "Later edits" }]);
  await page.reload();
  await page.getByRole("button", { name: "Recover local edits" }).click();
  await expect(page.locator(".project-sidebar-header strong")).toHaveText("Later edits");
  const retry = waitForProjectSave(page);
  await page.getByRole("button", { name: "Save project from project header" }).click();
  expect((await retry).status()).toBe(409);
  const saving = waitForProjectSave(page);
  await page.getByRole("button", { name: "Save local work as new project" }).click();
  const copy = Schema.decodeUnknownSync(Project)(await (await saving).json());
  expect(copy.id).not.toBe(saved.id);
  expect(copy.name).toBe("Later edits");
  expect(copy.items).toEqual(saved.items);
  const original = await page.request.get(path, {
    headers: { Authorization: "Bearer " + app.token },
  });
  expect(await original.json()).toMatchObject({
    name: "Committed without response",
    revision: saved.revision + 1,
  });
  await expect.poll(() => storedDrafts(page)).toEqual([]);
});

test("new project preserves an unrelated draft until explicitly discarded", async ({ page }) => {
  await seedRecovery(page);
  await newProject(page);
  const recover = page.getByRole("button", { name: "Recover local edits", exact: true });
  await expect(recover).toBeVisible();
  await page.reload();
  await recover.click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);

  await newProject(page);
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  await newProject(page);
  await page.getByRole("button", { name: "Discard changes", exact: true }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(0);
  await page.reload();
  await openProjectControls(page);
  await expect(recover).toBeHidden();
});

test("recovery skips malformed drafts without deleting them or reviving dismissed drafts", async ({
  page,
}) => {
  const legacy = await seedRecovery(page);
  const older = draftPrefix + "1";
  const newer = draftPrefix + "2";
  const invalid = {
    [draftPrefix + "3"]: JSON.stringify({ ...legacy, items: [] }),
    [draftPrefix + "4"]: "null",
    [draftPrefix + "5"]: "{",
  };
  await page.evaluate(
    (records) => {
      for (const [key, raw] of Object.entries(records)) localStorage.setItem(key, raw);
    },
    {
      [older]: JSON.stringify({ ...legacy, name: "Older" }),
      [newer]: JSON.stringify({ ...legacy, name: "Newer" }),
      ...invalid,
    },
  );
  await page.reload();
  const dismiss = page.getByRole("button", { name: "Dismiss", exact: true });
  const read = (key: string) => page.evaluate((k) => localStorage.getItem(k), key);
  for (const key of [newer, older]) {
    await dismiss.click();
    await expect.poll(() => read(key)).toBeNull();
  }
  await dismiss.click();
  await expect(dismiss).toBeHidden();
  expect(await read(recoveryKey + ".dismissed-legacy")).toBe(JSON.stringify(legacy));
  await page.reload();
  await openProjectControls(page);
  await expect(dismiss).toBeHidden();
  await expect(page.getByText(/Local recovery could not be/)).toBeHidden();
  for (const [key, raw] of Object.entries(invalid)) expect(await read(key)).toBe(raw);
});

test("recovery reports a storage read failure instead of skipping the record", async ({ page }) => {
  await seedRecovery(page);
  await page.addInitScript((recoveryKey) => {
    const get = Storage.prototype.getItem;
    Storage.prototype.getItem = function (key) {
      if (key === recoveryKey) throw new DOMException("Blocked for test", "SecurityError");
      return get.call(this, key);
    };
  }, recoveryKey);
  await page.reload();
  await expect(page.getByText(/Local recovery could not be read/)).toBeVisible();
});

for (const action of ["dismiss", "save"] as const) {
  test(`stale recovery ${action} preserves a newer legacy draft`, async ({ page, context }) => {
    const original = await seedRecovery(page);
    const other = await context.newPage();
    await other.goto("/");
    const newer = { ...original, name: "Newer draft from tab B", savedAt: original.savedAt + 1 };
    await other.evaluate(({ key, newer }) => localStorage.setItem(key, JSON.stringify(newer)), {
      key: recoveryKey,
      newer,
    });
    if (action === "dismiss") {
      await page.getByRole("button", { name: "Dismiss", exact: true }).click();
    } else {
      await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
      await saveProject(page);
    }
    await expect
      .poll(() => other.evaluate((key) => localStorage.getItem(key), recoveryKey))
      .toBe(JSON.stringify(newer));
    await other.reload();
    await other.getByRole("button", { name: "Recover local edits", exact: true }).click();
    await expect(other.locator(".project-sidebar-header strong")).toHaveText(newer.name);
  });
}

test("disposing the workspace during autosave preserves the unsaved draft", async ({ page }) => {
  const original = await seedRecovery(page);
  await page.getByRole("button", { name: "Recover local edits" }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  const access = page.getByRole("heading", { name: "VideoCutlist access" });
  await page.route(`**/api/v2/projects/${original.projectId}`, async (route) => {
    await page.evaluate(
      (event) => window.dispatchEvent(new Event(event)),
      authenticationRequiredEvent,
    );
    await expect(access).toBeVisible();
    await route.continue();
  });
  const cancelled = page.waitForEvent("requestfailed", (request) => request.method() === "PUT");
  await renameProject(page, "Keep on disconnect");
  await cancelled;
  await expect(access).toBeVisible();
  expect(await storedDrafts(page)).toMatchObject([
    { projectId: original.projectId, name: "Keep on disconnect" },
  ]);
  await page.reload();
  await expect(page.getByRole("button", { name: "Recover local edits" })).toBeVisible();
});

test("stale dismissal preserves another tab's independently captured draft", async ({
  page,
  context,
}) => {
  await seedRecovery(page);
  const other = await context.newPage();
  await other.goto("/");
  await other.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await pauseAutosave(other);
  await renameProject(other, "New independent draft");
  await expect
    .poll(async () => (await storedDrafts(other)).map((draft) => draft.name))
    .toEqual(["New independent draft"]);
  await page.getByRole("button", { name: "Dismiss", exact: true }).click();
  await expect
    .poll(async () => (await storedDrafts(other)).map((draft) => draft.name))
    .toEqual(["New independent draft"]);
  await other.reload();
  await other.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await expect(other.locator(".project-sidebar-header strong")).toHaveText("New independent draft");
});

test("two tabs retain independent drafts when either tab saves", async ({ page, context }) => {
  await seedRecovery(page);
  const other = await context.newPage();
  await other.goto("/");
  await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await other.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await pauseAutosave(page);
  await pauseAutosave(other);
  await renameProject(page, "Draft A");
  await renameProject(other, "Draft B");
  await expect
    .poll(async () => (await storedDrafts(page)).map((draft) => draft.name).sort())
    .toEqual(["Draft A", "Draft B"]);
  await page.unroute("**/api/v2/projects/*");
  await saveProject(page);
  await expect
    .poll(async () => (await storedDrafts(other)).map((draft) => draft.name))
    .toEqual(["Draft B"]);
  await saveProject(page);
  expect((await storedDrafts(other)).map((draft) => draft.name)).toEqual(["Draft B"]);
  await other.reload();
  await other.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await expect(other.locator(".project-sidebar-header strong")).toHaveText("Draft B");
});

test("saving after a local quota failure keeps a different project's draft", async ({ page }) => {
  const original = await seedRecovery(page);
  await newProject(page);
  await page.evaluate((prefix) => {
    const set = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key, value) {
      if (key.startsWith(prefix)) throw new DOMException("Full for test", "QuotaExceededError");
      set.call(this, key, value);
    };
  }, draftPrefix);
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  await expect(page.getByText(/Local recovery could not be saved/)).toBeVisible();
  const saved = await saveProject(page);
  expect(saved.id).not.toBe(original.projectId);
  await page.reload();
  await expect(page.getByRole("button", { name: "Recover local edits" })).toBeVisible();
});

test("failed recovery removal preserves the draft and reports storage failure", async ({
  page,
}) => {
  const original = await seedRecovery(page);
  await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await renameProject(page, "Keep this draft");
  await expect
    .poll(async () => (await storedDrafts(page)).map((draft) => draft.name))
    .toEqual(["Keep this draft"]);
  await page.reload();
  await expect(page.getByRole("button", { name: "Dismiss", exact: true })).toBeVisible();
  await page.evaluate((prefix) => {
    const remove = Storage.prototype.removeItem;
    Storage.prototype.removeItem = function (key) {
      if (key.startsWith(prefix)) throw new DOMException("Blocked for test", "SecurityError");
      return remove.call(this, key);
    };
  }, draftPrefix);
  await page.getByRole("button", { name: "Dismiss", exact: true }).click();
  await expect(page.getByText(/Local recovery could not be saved/)).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Recover local edits", exact: true }),
  ).toBeVisible();
  expect((await storedDrafts(page))[0]?.projectId).toBe(original.projectId);
  await page.reload();
  await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await expect(page.locator(".project-sidebar-header strong")).toHaveText("Keep this draft");
});

test("recovering and saving a prior tab's draft retires only that draft", async ({
  page,
  context,
}) => {
  await seedRecovery(page);
  const priorTab = await context.newPage();
  await priorTab.goto("/");
  for (const tab of [page, priorTab])
    await tab.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await pauseAutosave(page);
  await pauseAutosave(priorTab);
  await renameProject(page, "Independent draft");
  await expect
    .poll(async () => (await storedDrafts(page)).map((draft) => draft.name))
    .toEqual(["Independent draft"]);
  await renameProject(priorTab, "Draft from prior tab");
  await expect
    .poll(async () => (await storedDrafts(page)).map((draft) => draft.name).sort())
    .toEqual(["Draft from prior tab", "Independent draft"]);
  await priorTab.close();
  await page.reload();
  await page.unroute("**/api/v2/projects/*");
  await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await expect(page.locator(".project-sidebar-header strong")).toHaveText("Draft from prior tab");
  await saveProject(page);
  await page.reload();
  await expect
    .poll(async () => (await storedDrafts(page)).map((draft) => draft.name))
    .toEqual(["Independent draft"]);
  await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await expect(page.locator(".project-sidebar-header strong")).toHaveText("Independent draft");
});

test("failed restore leaves the namespaced draft available after reload", async ({ page }) => {
  const project = await seedRecovery(page);
  const [item] = project.items;
  if (!item) throw new Error("The recovery fixture must contain one media item.");
  const mediaPath = `**/api/v2/media/${item.mediaId}`;
  await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await renameProject(page, "Retry this draft");
  await expect
    .poll(async () => (await storedDrafts(page)).map((draft) => draft.name))
    .toEqual(["Retry this draft"]);
  await page.reload();
  await page.route(mediaPath, async (route) => {
    const response = await route.fetch();
    const media = Schema.decodeUnknownSync(Media)(await response.json());
    await route.fulfill({ response, json: { ...media, durationMs: 100 } });
  });
  await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await page.getByRole("button", { name: "Project menu", exact: true }).click();
  await page.getByRole("menuitem", { name: "Project tools", exact: true }).click();
  await expect(
    page.getByText("Project could not be loaded. Check its media and try again."),
  ).toBeVisible();
  expect((await storedDrafts(page)).map((draft) => draft.name)).toEqual(["Retry this draft"]);
  await page.unroute(mediaPath);
  await page.reload();
  await page.getByRole("button", { name: "Recover local edits", exact: true }).click();
  await expect(page.locator(".project-sidebar-header strong")).toHaveText("Retry this draft");
});
