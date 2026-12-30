import { expect, type Page, test } from "@playwright/test";

import { createSpaceAndSelect, fixturePath, uniqueSuffix, uploadFileWithToolbar } from "./helpers";

// Everything a click opens must also open with the keyboard, and exactly once: rows and cards
// send the request themselves, while the link inside them takes the focus.

function countRequests(page: Page, path: RegExp) {
	const requests: string[] = [];
	page.on("request", (request) => {
		if (path.test(new URL(request.url()).pathname)) requests.push(request.url());
	});
	return requests;
}

test.describe("keyboard focus", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("returns to the Actions button after a dialog of its menu closes", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Focus ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));
		await page.reload();
		const actions = page.locator(".js-list-item").filter({ hasText: "upload-alpha.txt" })
			.getByRole("button", { name: "Actions", exact: true });
		await actions.focus();
		await page.keyboard.press("Enter");
		const rename = page.getByRole("menu").filter({ visible: true })
			.locator("[data-menu-option]").filter({ hasText: "Rename" });
		// The entries load when the menu opens, and react as soon as htmx has settled them.
		await expect(rename).not.toHaveClass(/htmx-added/);
		await rename.focus();
		await page.keyboard.press("Enter");
		const name = page.getByRole("textbox", { name: "New name" });
		await expect(name).toBeFocused();
		await page.keyboard.press("Escape");
		await expect(name).toHaveCount(0);
		await expect(actions).toBeFocused();
	});
});

test.describe("keyboard access @state", () => {
	test.use({ storageState: "e2e/.auth/admin.json", viewport: { width: 1600, height: 900 } });

	test("opens Spaces, files, and view options without a mouse", async ({ page }) => {
		const spaceName = `E2E Keyboard ${uniqueSuffix()}`;
		await createSpaceAndSelect(page, spaceName);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));

		await test.step("Space card", async () => {
			const spaceURL = page.url().replace(/\?.*/, "");
			await page.goto(spaceURL.replace(/\/space\/.*/, "/spaces/"));
			const card = page.getByRole("link", { name: spaceName, exact: true });
			await card.focus();
			await page.keyboard.press("Enter");
			await expect(page).toHaveURL(new RegExp(spaceURL.replace(/^https?:\/\/[^/]+/, "")));
		});

		await test.step("file in a list", async () => {
			const file = page.getByRole("link", { name: "upload-alpha.txt", exact: true });
			await expect(file).toBeVisible();
			const requests = countRequests(page, /\/browse\/[^/]+\/file\/[^/]+$/);
			await file.focus();
			await page.keyboard.press("Enter");
			await expect(page.locator(".js-detail-content > *").first()).toBeVisible();
			await expect(page.locator(".js-list-item").filter({ has: file }).getByRole("radio", { includeHidden: true }))
				.toBeChecked();
			expect(requests).toHaveLength(1);
			await page.locator(".js-detail").getByRole("link", { name: "Close preview", exact: true }).click();
			await expect(page.locator(".js-detail-content > *")).toHaveCount(0);
		});

		const viewOptions = page.locator('[data-tooltip="Change file list view"]').first();
		const viewMenu = page.getByRole("menu").filter({ visible: true });
		try {
			await test.step("view options", async () => {
				await viewOptions.focus();
				await page.keyboard.press("Enter");
				await viewMenu.getByRole("menuitemradio", { name: "List", exact: true }).focus();
				await page.keyboard.press("ArrowDown");
					await expect(viewMenu.getByRole("menuitemradio", { name: "Table", exact: true })).toBeFocused();
				// the tooltip of the button would cover its menu
				await expect(page.getByRole("tooltip").filter({ visible: true })).toHaveCount(0);
				await page.keyboard.press("Enter");
				await expect(page.locator(".js-table")).toBeVisible();
			});

			await test.step("file in a table", async () => {
				const file = page.locator(".js-table").getByRole("link", { name: "upload-alpha.txt", exact: true });
				await file.focus();
				await page.keyboard.press("Enter");
				await expect(page.locator(".js-detail-content > *").first()).toBeVisible();
				await expect(page.locator(".js-table-row-selected")).toHaveCount(1);
				await page.locator(".js-detail").getByRole("link", { name: "Close preview", exact: true }).click();
			});
		} finally {
			await viewOptions.click();
			await viewMenu.getByText("List", { exact: true }).click();
		}
		await expect(page.locator(".js-table")).toHaveCount(0);
	});
});
