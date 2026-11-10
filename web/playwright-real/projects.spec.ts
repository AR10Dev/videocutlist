import * as Schema from "effect/Schema";
import { Project } from "../src/generated/effect-api";
import { addMediaWithSegments, loadProject, saveProject, waitForProjectSave } from "./actions";
import { connectContext, expect, test } from "./fixtures";

test("empty export options conform to the project contract on save and load", async ({
  page,
  app,
  request,
}) => {
  await page.goto("/");
  await addMediaWithSegments(page, "sintel-trailer.mp4");
  const saving = waitForProjectSave(page);
  await saveProject(page);
  const saved = Schema.decodeUnknownSync(Project)(await (await saving).json());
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
  expect(Schema.decodeUnknownSync(Project)(await updated.json()).items[0].exportOptions).toEqual(
    {},
  );
  const loaded = await request.get(url, { headers });
  expect(loaded.status()).toBe(200);
  expect(Schema.decodeUnknownSync(Project)(await loaded.json()).items[0].exportOptions).toEqual({});
  await page.reload();
  await loadProject(page, saved.id, saved.name);
  await expect(page.locator(".cut-row[data-segment-id]")).toHaveCount(2);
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
  expect(saved.items[0].segments).toHaveLength(2);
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
