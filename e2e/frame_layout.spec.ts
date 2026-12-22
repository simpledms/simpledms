import { expect, type Page, test } from "@playwright/test";

import { createSpaceAndSelect, fixturePath, uniqueSuffix, uploadFileWithToolbar } from "./helpers";

declare global {
	interface Window {
		viewTransitionClasses: string[];
	}
}

// recordViewTransitions keeps the classes of the root element at the start of each view transition.
async function recordViewTransitions(page: Page) {
	await page.addInitScript(() => {
		window.viewTransitionClasses = [];
		const start = document.startViewTransition.bind(document);
		document.startViewTransition = ((update: () => void) => {
			window.viewTransitionClasses.push(document.documentElement.className);
			return start(update);
		}) as typeof document.startViewTransition;
	});
}

async function takeViewTransitions(page: Page) {
	return page.evaluate(() => window.viewTransitionClasses.splice(0));
}

const dockedSideSheet = (page: Page, id: string) => page.locator(`dialog#${id}[open]:not(:modal)`);

test.describe("frame layout", () => {
	test.use({ storageState: "e2e/.auth/admin.json", viewport: { width: 1600, height: 900 } });

	test("sets the panes 12px from the window's edges and from each other", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Frame ${uniqueSuffix()}`);
		await expect(dockedSideSheet(page, "filtersDialog")).toBeVisible();

		const rail = (await page.locator("#navigationRailAndBar").boundingBox())!;
		const list = (await page.locator(".js-list-detail-list").boundingBox())!;
		const sheet = (await page.locator("#filtersDialog").boundingBox())!;
		expect(list.x).toBeCloseTo(rail.x + rail.width);
		for (const pane of [list, sheet]) {
			expect(pane.y).toBeCloseTo(12);
			expect(pane.y + pane.height).toBeCloseTo(900 - 12);
		}
		expect(sheet.x - (list.x + list.width)).toBeCloseTo(12);
		expect(sheet.x + sheet.width).toBeCloseTo(1600 - 12);
	});

	test("animates side sheets that the user closes and opens", async ({ page }) => {
		await recordViewTransitions(page);
		await createSpaceAndSelect(page, `E2E Sheet ${uniqueSuffix()}`);
		const filters = dockedSideSheet(page, "filtersDialog");
		await expect(filters).toBeVisible();
		// it opened on its own, together with the page
		expect(await takeViewTransitions(page)).toEqual([]);

		await filters.getByRole("button", { name: "close", exact: true }).click();
		await expect(filters).toBeHidden();
		expect(await takeViewTransitions(page)).toEqual(["layout-transition"]);

		await page.getByRole("button", { name: "Filters", exact: true }).click();
		await expect(filters).toBeVisible();
		expect(await takeViewTransitions(page)).toEqual(["layout-transition"]);
	});

	test("does not animate with reduced motion", async ({ page }) => {
		await page.emulateMedia({ reducedMotion: "reduce" });
		await recordViewTransitions(page);
		await createSpaceAndSelect(page, `E2E Motion ${uniqueSuffix()}`);
		const filters = dockedSideSheet(page, "filtersDialog");
		await filters.getByRole("button", { name: "close", exact: true }).click();
		await expect(filters).toBeHidden();
		expect(await takeViewTransitions(page)).toEqual([]);
	});

	test("animates the detail and returns to the filters when it closes", async ({ page }) => {
		await recordViewTransitions(page);
		await createSpaceAndSelect(page, `E2E Detail ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));
		await takeViewTransitions(page);

		await page.getByRole("heading", { name: "upload-alpha.txt", exact: true }).first().click();
		await expect(dockedSideSheet(page, "fileDetailsSideSheet")).toBeVisible();
		expect(await takeViewTransitions(page)).toHaveLength(1);

		await page.locator(".js-detail").getByRole("link", { name: "close", exact: true }).click();
		await expect(dockedSideSheet(page, "filtersDialog")).toBeVisible();
		await expect(page.locator(".js-side-sheet-placeholder")).toHaveCount(0);
		await expect(page.locator(".js-detail-content > *")).toHaveCount(0);
		await expect(page).toHaveURL(/side_sheet=filtersDialog/);
		expect(await takeViewTransitions(page)).toHaveLength(1);
	});
});
