import { expect, type Page, test } from "@playwright/test";

import { createSpaceAndSelect, fixturePath, uniqueSuffix, uploadFileWithToolbar } from "./helpers";

async function selectFileListView(page: Page, view: "List" | "Table") {
	await page.locator('[data-tooltip="Change file list view"]').first().click();
	const preferenceSaved = page.waitForResponse((response) =>
		response.url().includes("/update-file-list-preferences-cmd"));
	await page.getByRole("menu").filter({ visible: true }).getByText(view, { exact: true }).click();
	expect((await preferenceSaved).ok()).toBeTruthy();
}

// The view is a preference of the account, so the test must not run beside others that expect the
// list view.
test.describe("file list table @state", () => {
	test.use({ storageState: "e2e/.auth/admin.json", viewport: { width: 1600, height: 900 } });

	test("shows only the name column with a summary beside a detail", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Table ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));
		await selectFileListView(page, "Table");
		try {
			const table = page.locator(".js-table");
			const sizeHeader = table.getByRole("columnheader", { name: "Size" });
			const nameCell = table.getByRole("cell", { name: "upload-alpha.txt" });
			await expect(sizeHeader).toBeVisible();
			await expect(nameCell.locator(".js-table-narrow").first()).toBeHidden();

			await nameCell.click();
			await expect(page.locator(".js-detail-content > *").first()).toBeVisible();
			await expect(table.getByRole("columnheader", { name: "Name" })).toBeVisible();
			await expect(sizeHeader).toBeHidden();
			await expect(nameCell).toContainText(/\d+(\.\d+)? k?B/);
			await expect(table.locator(".js-table-row-selected")).toHaveCount(1);

			await page.locator(".js-detail").getByRole("link", { name: "Close preview", exact: true }).click();
			await expect(sizeHeader).toBeVisible();
			await expect(table.locator(".js-table-row-selected")).toHaveCount(0);
		} finally {
			await selectFileListView(page, "List");
		}
		await expect(page.locator(".js-table")).toHaveCount(0);
	});

	test("scrolls horizontally below its header when the columns do not fit", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Table ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));
		await selectFileListView(page, "Table");
		try {
			const table = page.locator(".js-table");
			await expect(table).toBeVisible();
			// the narrowest list that still shows all columns
			await page.locator(".js-list-detail-list").evaluate((element) => {
				(element as HTMLElement).style.width = "42rem";
			});
			const sizeHeader = table.getByRole("columnheader", { name: "Size" });
			await sizeHeader.scrollIntoViewIfNeeded();
			await expect(sizeHeader).toBeInViewport({ ratio: 1 });
			expect(await page.evaluate(() =>
				document.documentElement.scrollWidth <= document.documentElement.clientWidth,
			)).toBe(true);
		} finally {
			await selectFileListView(page, "List");
		}
	});
});
