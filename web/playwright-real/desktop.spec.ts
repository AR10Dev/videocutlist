import { expect, test } from "./fixtures";
import { openTask, setRange } from "./actions";

test("desktop keeps local drafts and export defaults out of server workspaces", async ({
  page,
  app,
}) => {
  await page.addInitScript((token) => {
    const locations: { id: string; folder: string; subfolder: string }[] = [];
    window.go = {
      desktop: {
        Bridge: {
          Profiles: async () => [
            { id: "saved", library: "/saved", auto: false, saved: false, server: "", exports: "" },
          ],
          Disconnect: async () => {},
          ChooseDirectory: async (exports) => (exports ? "/out" : "/media"),
          OpenOutputFolder: async () => {},
          SourceFolder: async () => "/media/Trips",
          AddExportLocation: async (id, name) => {
            if (id !== "local" || name.includes("/")) throw new Error("invalid folder");
            const entry = {
              id: name ? "local-child" : "local-picked",
              folder: name ? "" : "/media/Edited",
              subfolder: name,
            };
            locations.push(entry);
            return entry;
          },
          Connect: async ({ server }, password) => {
            if (server && password !== "test-secret") throw new Error("Access denied");
            return {
              id: server ? "remote" : "local",
              address: location.origin,
              token,
              exports: "",
              locations: server ? [] : locations,
            };
          },
          Forget: async () => {},
          ExportOwnership: async (id, restore) => {
            if (id !== "saved") throw new Error("Unexpected workspace");
            sessionStorage.setItem("maintenance", restore ? "restore" : "backup");
          },
          SaveCutList: async () => {},
          Download: async () => {},
          CancelDownload: async () => {},
        },
      },
    };
  }, app.token);
  await page.route("**/api/v2/destinations", async (route) => {
    const desktop = await page.evaluate(() => window.VIDEOCUTLIST_CONFIG?.desktop);
    if (desktop?.server !== "") return route.fallback();
    return route.fulfill({
      json: {
        destinations: [
          { id: "subfolder", label: "Subfolder beside source · Exports", kind: "source_adjacent" },
          { id: "beside", label: "Same folder as source", kind: "source_adjacent" },
          { id: "download", label: "Downloads", kind: "download" },
          ...desktop.locations.map((item) => ({
            id: item.id,
            label: item.subfolder || "Custom folder",
            kind: item.folder ? "archive" : "source_adjacent",
          })),
        ],
        capabilities: { saveBesideSource: true },
      },
    });
  });
  await page.route("**/api/v2/projects/*", (route) =>
    route.request().method() === "PUT" ? route.abort() : route.fallback(),
  );
  const button = (name: string | RegExp) => page.getByRole("button", { name, exact: true });
  const local = async () => {
    await button(/^Media folder/).click();
    await expect(button(/^Export folder/)).toHaveCount(0);
    await button("Open workspace").click();
  };
  const leave = async () => {
    await button("Project menu").click();
    await page.getByRole("menuitem", { name: /Switch workspace/ }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Switch workspace" }).click();
    await expect(button("This device")).toBeEnabled();
  };
  const selectMedia = () => button(/^Select sintel-trailer\.mp4/).click();
  const destination = async (id: string) => {
    await openTask(page, "Export");
    await expect(page.getByRole("combobox", { name: "Destination", exact: true })).toHaveValue(id);
  };
  await page.goto("/");
  await button("/saved").click();
  await page.getByText("Backup and restore", { exact: true }).click();
  await button("Prepare checksums").click();
  await expect(page.getByRole("status")).toContainText("Checksums prepared");
  await button("Verify restored exports").click();
  await button("Cancel").click();
  expect(await page.evaluate(() => sessionStorage.getItem("maintenance"))).toBe("backup");
  await button("Verify restored exports").click();
  await button("Verify exports").click();
  await expect(page.getByRole("status")).toContainText("Verified exports reconnected");
  expect(await page.evaluate(() => sessionStorage.getItem("maintenance"))).toBe("restore");
  await button("Connect to a server").click();
  await expect(page.getByText("Backup and restore")).toHaveCount(0);
  await button("This device").click();
  await local();
  await selectMedia();
  await setRange(page, 100, 700);
  await destination("subfolder");
  const select = page.getByRole("combobox", { name: "Destination", exact: true });
  const preview = page.getByRole("list", { name: "Output preview" });
  await expect(preview).toContainText("/media/Trips/Exports/sintel-trailer-1-….mkv");
  const name = page.getByLabel("Folder name");
  await name.fill("../unsafe");
  await button("Apply").click();
  await expect(page.getByText(/Could not select that folder/)).toBeVisible();
  await expect(button("Create clips")).toBeDisabled();
  await name.fill("Edited clips");
  await button("Apply").click();
  await expect(select).toHaveValue("local-child");
  await expect(preview).toContainText("/media/Trips/Edited clips/");
  await select.selectOption("beside");
  await expect(preview).toContainText("/media/Trips/sintel-trailer");
  await button("Browse for a custom folder").click();
  await expect(select).toHaveValue("local-picked");
  await expect(preview).toContainText("/media/Edited/sintel-trailer");
  const remember = page.getByLabel("Remember this choice for new videos");
  await remember.uncheck();
  await select.selectOption("download");
  await expect(preview).toContainText("Download");
  await expect.poll(() => page.evaluate(() => JSON.stringify(localStorage))).toContain("subfolder");
  await select.selectOption("local-picked");
  await remember.check();
  await expect
    .poll(() => page.evaluate(() => JSON.stringify(localStorage)))
    .toContain("local-picked");
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain("/media/Edited");
  await expect
    .poll(() =>
      page.evaluate(() =>
        Object.keys(localStorage).some((key) =>
          key.startsWith("desktop.local.videocutlist.project-recovery.v1.draft."),
        ),
      ),
    )
    .toBe(true);
  await leave();
  await button("Connect to a server").click();
  await page.getByLabel("Server URL").fill("https://studio.example");
  await button("Connect").click();
  await expect(page.getByRole("alert")).toHaveText("Access denied");
  await page.getByLabel("Access token").fill("test-secret");
  await button("Connect").click();
  await selectMedia();
  await destination("download");
  await expect(button("Browse for a custom folder")).toHaveCount(0);
  await expect(button("Recover local edits")).toHaveCount(0);
  await page.route("**/api/v2/settings", (route) => route.fulfill({ status: 401 }));
  await button("Settings").click();
  await expect(page.getByText(/Server access expired/)).toBeVisible();
  await button("Back to editor").click();
  await page.unroute("**/api/v2/settings");
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain("test-secret");
  await leave();
  await local();
  await selectMedia();
  await destination("local-picked");
  await button("Recover local edits").click();
  await expect(page.getByText(/Server access expired/)).toHaveCount(0);
  await openTask(page, "Cuts");
  await expect(button(/^Select cut 1: .*00:00\.100 – 00:00\.700/)).toBeVisible();
});
