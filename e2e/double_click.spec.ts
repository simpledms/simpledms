import { expect, test, type Page } from "@playwright/test";

import { createSpaceAndSelect, textFile, uniqueSuffix, uploadFileWithToolbar } from "./helpers";

// countRequests counts the requests to the command, which answers as slowly as over the internet.
async function countRequests(page: Page, command: string) {
	const requests: string[] = [];
	await page.route(`**/${command}`, async (route) => {
		requests.push(route.request().url());
		await new Promise((resolve) => setTimeout(resolve, 300));
		await route.continue();
	});
	return requests;
}

test.describe("double clicks", () => {
	test.use({ storageState: "e2e/.auth/admin.json", viewport: { width: 1440, height: 900 } });

	test("a form is sent once", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Double ${uniqueSuffix()}`);
		await page.getByRole("link", { name: "Create folder", exact: true }).first().click();
		await page.getByRole("textbox", { name: "Folder name" }).fill("Once");
		const requests = await countRequests(page, "make-dir-cmd");
		await page.getByRole("button", { name: "Create", exact: true }).dblclick();
		await expect(page.getByRole("heading", { name: "Once" })).toBeVisible();
		await page.waitForTimeout(1_000);
		expect(requests).toHaveLength(1);
		await expect(page.getByRole("alert")).toHaveCount(0);
	});

	test("the file clicked last stays open", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Last ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, ["a.txt", "b.txt"].map((name) => textFile(name)));
		let answered = false;
		await page.route("**/file/*", async (route) => {
			if (!answered) {
				answered = true;
				await new Promise((resolve) => setTimeout(resolve, 1_000));
			}
			await route.continue().catch(() => {}); // the page cancelled the request
		});
		await page.getByRole("link", { name: "a.txt" }).first().click();
		await page.getByRole("link", { name: "b.txt" }).first().click();
		await expect(page.locator("#details > header")).toContainText("b.txt");
		await page.waitForTimeout(1_500);
		await expect(page.locator("#details > header")).toContainText("b.txt");
	});

	test("Mark as done works with the keyboard", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Done ${uniqueSuffix()}`);
		await page.goto(page.url().replace(/\/browse\/(\?.*)?$/, "/inbox/"));
		await uploadFileWithToolbar(page, textFile("a.txt"));
		await page.getByRole("link", { name: "a.txt" }).first().click();
		const requests = await countRequests(page, "mark-as-done-cmd");
		await page.getByRole("link", { name: "Mark as done" }).focus();
		await page.keyboard.press("Enter");
		await expect.poll(() => requests).toHaveLength(1);
	});

	// The next file opens in place, with its button under the pointer.
	test("Mark as done files only the open file", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Inbox ${uniqueSuffix()}`);
		await page.goto(page.url().replace(/\/browse\/(\?.*)?$/, "/inbox/"));
		await uploadFileWithToolbar(page, ["a.txt", "b.txt", "c.txt"].map((name) => textFile(name)));
		await page.getByRole("link", { name: "a.txt" }).first().click();
		const requests = await countRequests(page, "mark-as-done-cmd");
		await page.getByRole("link", { name: "Mark as done" }).click();
		await expect(page.locator("#details > header")).not.toContainText("a.txt");
		await page.mouse.down({ clickCount: 2 });
		await page.mouse.up({ clickCount: 2 });
		await page.waitForTimeout(1_000);
		expect(requests).toHaveLength(1);
	});
});
