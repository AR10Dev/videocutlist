import { expect, test } from "./fixtures";
import { openTask, setRange } from "./actions";

test("desktop keeps local drafts and export defaults out of server workspaces", async ({
  page,
  app,
}) => {
  await page.addInitScript((token) => {
    window.go = {
      desktop: {
        Bridge: {
          Profiles: async () => [],
          Disconnect: async () => {},
          ChooseDirectory: async (exports) => (exports ? "/out" : "/media"),
          Connect: async ({ server }, password) => {
            if (server && password !== "test-secret") throw new Error("Access denied");
            return { id: server ? "remote" : "local", address: location.origin, token };
          },
          Forget: async () => {},
          SaveCutList: async () => {},
          Download: async () => {},
          CancelDownload: async () => {},
        },
      },
    };
  }, app.token);
  await page.route("**/api/v2/projects/*", (route) =>
    route.request().method() === "PUT" ? route.abort() : route.fallback(),
  );
  const button = (name: string | RegExp) => page.getByRole("button", { name, exact: true });
  const local = async () => {
    await button(/^Media folder/).click();
    await button(/^Export folder/).click();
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
    await page.locator(".export-options > summary").click();
    await expect(page.getByRole("combobox", { name: "Destination", exact: true })).toHaveValue(id);
  };
  await page.goto("/");
  await local();
  await selectMedia();
  await setRange(page, 100, 700);
  await destination("server");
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
  await expect(button("Recover local edits")).toHaveCount(0);
  await page.route("**/api/v2/settings", (route) => route.fulfill({ status: 401 }));
  await button("Settings").click();
  await expect(page.getByText(/Server access expired/)).toBeVisible();
  await button("Back to editor").click();
  await page.unroute("**/api/v2/settings");
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain("test-secret");
  await leave();
  await local();
  await button("Recover local edits").click();
  await expect(page.getByText(/Server access expired/)).toHaveCount(0);
  await expect(button(/^Select cut 1: .*00:00\.100 – 00:00\.700/)).toBeVisible();
});
