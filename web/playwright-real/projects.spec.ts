import { readFile, rename, utimes } from "node:fs/promises";
import { resolve } from "node:path";
import * as Schema from "effect/Schema";
import { Project } from "../src/generated/effect-api";
import {
  addMediaWithSegments,
  loadProject,
  newProject,
  saveProject,
  waitForProjectSave,
} from "./actions";
import { connectContext, expect, test } from "./fixtures";

test("history restores as a new revision, JSON and a duplicate retain the cut list", async ({
  page,
}) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const original = await saveProject(page);
  await page.getByRole("button", { name: "Project menu" }).click();
  await page.getByRole("menuitem", { name: "Project tools" }).click();
  const name = page.getByLabel("Project name", { exact: true });
  const changed = waitForProjectSave(page);
  await name.fill("New name");
  await changed;
  await page.getByText("Revision history", { exact: true }).click();
  await page.getByLabel("Previous revision").fill(String(original.revision));
  await page.getByRole("button", { name: "Open revision" }).click();
  await expect(name).toHaveValue(original.name);
  const restored = waitForProjectSave(page);
  await page.getByRole("button", { name: "Save project", exact: true }).click();
  const latest = Schema.decodeUnknownSync(Project)(await (await restored).json());
  expect(latest.id).toBe(original.id);
  expect(latest.revision).toBeGreaterThan(original.revision + 1);
  const download = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download project JSON" }).click();
  const data: unknown = JSON.parse(await readFile(await (await download).path(), "utf8"));
  expect(data).toMatchObject({ items: latest.items });
  const duplicate = waitForProjectSave(page);
  await page.getByRole("button", { name: "Duplicate project" }).click();
  const other = Schema.decodeUnknownSync(Project)(await (await duplicate).json());
  expect(other.id).not.toBe(latest.id);
  expect(other.items).toEqual(latest.items);
  expect(other.revision).toBe(1);
});

test("empty export options conform to the project contract on save and load", async ({
  page,
  app,
  request,
}) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const saved = await saveProject(page);
  const url = `${app.baseURL}/api/v2/projects/${saved.id}`;
  const headers = { Authorization: `Bearer ${app.token}` };
  const updated = await request.put(url, {
    headers,
    data: {
      name: saved.name,
      revision: saved.revision,
      schemaVersion: saved.schemaVersion,
      items: saved.items.map((item) => ({ ...item, exportOptions: {} })),
    },
  });
  expect(updated.status()).toBe(200);
  expect(Schema.decodeUnknownSync(Project)(await updated.json()).items[0]?.exportOptions).toEqual(
    {},
  );
  const loaded = await request.get(url, { headers });
  expect(loaded.status()).toBe(200);
  expect(Schema.decodeUnknownSync(Project)(await loaded.json()).items[0]?.exportOptions).toEqual(
    {},
  );
  await page.reload();
  await loadProject(page, saved.id, saved.name);
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
});

test("an edit during the first save of an imported project is autosaved as the next revision", async ({
  page,
}) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const original = await saveProject(page);

  await page.getByRole("button", { name: "Project menu" }).click();
  await page.getByRole("menuitem", { name: "Project tools" }).click();
  await page.getByText("Interchange", { exact: true }).click();
  await page.getByLabel("Import cut list").setInputFiles({
    name: "cuts.json",
    mimeType: "application/json",
    buffer: Buffer.from(JSON.stringify({ ...original, name: "Imported" })),
  });
  const name = page.getByLabel("Project name", { exact: true });
  await expect(name).toHaveValue("Imported");
  await expect(page.getByText(/Revision 0$/)).toBeVisible();

  await page.route(
    "**/api/v2/projects/*",
    async (route) => {
      const response = await route.fetch();
      await name.fill("Edited while saving");
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  const latest = page.waitForResponse(
    (response) =>
      response.request().method() === "PUT" &&
      response.request().postData()?.includes("Edited while saving") === true,
  );
  await page.getByRole("button", { name: "Save project", exact: true }).click();
  const saved = Schema.decodeUnknownSync(Project)(await (await latest).json());
  expect(saved.id).not.toBe(original.id);
  expect(saved.revision).toBe(2);
  expect(saved.name).toBe("Edited while saving");
  expect(saved.items[0]?.segments).toEqual(original.items[0]?.segments);
  await expect(page.getByText(/Revision 2$/)).toBeVisible();
});

test("a pending load cannot overwrite a newer local edit", async ({ page }) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const saved = await saveProject(page);
  await page.getByRole("button", { name: "Project menu" }).click();
  await page.getByRole("menuitem", { name: "Load project" }).click();
  await page.route(
    `**/api/v2/projects/${saved.id}`,
    async (route) => {
      const response = await route.fetch();
      await page.getByLabel("Project name", { exact: true }).fill("Newer edit");
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  const autosave = waitForProjectSave(page);
  await page.getByRole("button", { name: saved.name, exact: true }).click();
  const updated = Schema.decodeUnknownSync(Project)(await (await autosave).json());
  expect(updated.name).toBe("Newer edit");
  await expect(page.getByLabel("Project name", { exact: true })).toHaveValue(updated.name);
});

test("discard confirmation keeps focus in the topmost dialog and restores it on Escape", async ({
  page,
}) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const saved = await saveProject(page);
  // Keep the new project dirty even if the autosave timer fires during keyboard navigation.
  await page.route("**/api/v2/projects/*", (route) =>
    route.request().method() === "PUT" ? route.abort() : route.fallback(),
  );
  await newProject(page);
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const projectMenu = page.getByRole("button", { name: "Project menu", exact: true });
  const confirmation = page.getByRole("dialog", { name: "Discard unsaved changes?", exact: true });
  const cancel = confirmation.getByRole("button", { name: "Cancel", exact: true });
  const discard = confirmation.getByRole("button", { name: "Discard changes", exact: true });

  await newProject(page);
  await expect(cancel).toBeFocused();
  await cancel.click();
  await expect(confirmation).toBeHidden();
  await expect(projectMenu).toBeFocused();

  await projectMenu.click();
  await page.getByRole("menuitem", { name: "Load project", exact: true }).click();
  const tools = page.getByRole("dialog", { name: "Project tools", exact: true });
  const closeTools = tools.getByRole("button", { name: "Close project tools", exact: true });
  await expect(closeTools).toBeFocused();
  const savedProject = tools.getByRole("button", { name: saved.name, exact: true });
  await savedProject.click();

  await expect(cancel).toBeFocused();
  await savedProject.evaluate((button) => button.focus());
  await expect(cancel).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(discard).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(confirmation).toBeHidden();
  await expect(savedProject).toBeFocused();

  await savedProject.click();
  const loading = page.waitForResponse(
    (response) =>
      response.request().method() === "GET" &&
      new URL(response.url()).pathname === `/api/v2/projects/${saved.id}`,
  );
  await discard.click();
  expect((await loading).status()).toBe(200);
  await expect(tools).toBeVisible();
  await closeTools.click();
  await expect(projectMenu).toBeFocused();
});

test("saved project pagination keeps focus until the final page", async ({ page }) => {
  await page.route("**/api/v2/projects?*", (route) => {
    const cursor = new URL(route.request().url()).searchParams.get("cursor");
    const position = cursor === "last" ? 3 : cursor === "next" ? 2 : 1;
    return route.fulfill({
      json: {
        items: [
          {
            id: `p_projectfixture${position}`,
            name: `Saved project ${position}`,
            revision: 1,
            updatedAt: "2026-01-01T00:00:00Z",
          },
        ],
        nextCursor: position === 1 ? "next" : position === 2 ? "last" : null,
      },
    });
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Project menu" }).click();
  await page.getByRole("menuitem", { name: "Load project", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Project tools" });
  const more = dialog.getByRole("button", { name: "Load more projects", exact: true });
  await expect(more).toBeEnabled();
  await more.press("Enter");
  await expect(dialog.getByRole("button", { name: "Saved project 2" })).toBeVisible();
  await expect(more).toBeFocused();
  await expect(more).toBeEnabled();
  await more.press("Enter");
  await expect(dialog.getByRole("button", { name: "Saved project 3" })).toBeFocused();
  await expect(more).toHaveCount(0);
});

test("replaced and missing sources require confirmation before saved cuts can be reused", async ({
  page,
  app,
  request,
}) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const saved = await saveProject(page);
  const source = resolve(app.mediaRoot, "sintel-trailer.mp4");
  await app.stop();
  await utimes(source, 1000, 1000);
  await app.restart();
  const response = await request.post(`${app.baseURL}/api/v2/projects/${saved.id}/exports`, {
    headers: { Authorization: `Bearer ${app.token}`, "Idempotency-Key": "changed-source" },
    data: { projectRevision: saved.revision, itemIds: saved.items.map((item) => item.id) },
  });
  expect(response.status()).toBe(409);
  await page.goto(app.baseURL);
  await loadProject(page, saved.id, saved.name);
  await page.getByRole("button", { name: "Relink to sintel-trailer.mp4" }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  const changed = await saveProject(page);
  expect(changed.items[0]?.sourceFingerprint).not.toBe(saved.items[0]?.sourceFingerprint);
  await app.stop();
  await rename(source, resolve(app.mediaRoot, "moved.mp4"));
  await app.restart();
  await page.goto(app.baseURL);
  await loadProject(page, saved.id, saved.name);
  await expect(
    page.getByRole("alert").filter({ hasText: "sintel-trailer.mp4 is missing or changed" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Select moved.mp4" }).click();
  await page.getByRole("button", { name: "Relink to moved.mp4" }).click();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  const moved = await saveProject(page);
  expect(moved.items[0]?.mediaId).not.toBe(saved.items[0]?.mediaId);
  expect(moved.items[0]?.segments).toEqual(saved.items[0]?.segments);
});

test("saves real cuts and restores them after a process restart", async ({
  page,
  context,
  app,
  request,
}) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  await page.getByRole("button", { name: "Project menu", exact: true }).click();
  await page.getByRole("menuitem", { name: "Project tools", exact: true }).click();
  await page.getByLabel("Project name").fill("Restart persistence");
  const savedResponse = waitForProjectSave(page);
  await page.getByRole("button", { name: "Save project", exact: true }).click();
  const response = await savedResponse;
  expect(response.status()).toBe(200);
  const saved = (await response.json()) as Project;
  expect(saved.items).toHaveLength(1);
  expect(saved.items[0]?.segments).toHaveLength(2);
  await page.getByRole("button", { name: "Close project tools", exact: true }).click();
  await expect(page.getByRole("status", { name: "Project status" })).toHaveText("Saved");
  await page.reload();
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);

  await app.restart();
  await connectContext(context, app);
  await page.goto(app.baseURL);
  await loadProject(page, saved.id, saved.name);
  await expect(page.locator(".project-sidebar-header strong")).toHaveText(saved.name);
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
  const persisted = await request.get(`${app.baseURL}/api/v2/projects/${saved.id}`, {
    headers: { Authorization: `Bearer ${app.token}` },
  });
  expect(persisted.status()).toBe(200);
  expect(((await persisted.json()) as Project).items).toEqual(saved.items);
});
