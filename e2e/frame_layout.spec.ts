import { expect, type Page, test } from "@playwright/test";
import { copyFile } from "node:fs/promises";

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

	for (const width of [390, 900]) {
		test(`filter dialog controls at ${width}px`, async ({ page }) => {
			await page.setViewportSize({ width, height: 900 });
			await createSpaceAndSelect(page, `E2E Filters ${uniqueSuffix()}`);
			const open = page.getByRole("button", { name: "Filters", exact: true });
			await expect(open.locator("i:visible")).toHaveText("filter_list");
			await open.click();
			const dialog = page.locator("dialog#filtersDialog:modal");
			const close = dialog.getByRole("button", { name: "Close dialog", exact: true });
			await expect(close.locator("i:visible")).toHaveText("close");
			const title = dialog.locator("h2").first();
			expect((await close.boundingBox())!.x < (await title.boundingBox())!.x).toBe(width < 600);
			await close.click();
			await expect(dialog).toBeHidden();
		});
	}

	test("animates side sheets that the user closes and opens", async ({ page }) => {
		await recordViewTransitions(page);
		await createSpaceAndSelect(page, `E2E Sheet ${uniqueSuffix()}`);
		const filters = dockedSideSheet(page, "filtersDialog");
		await expect(filters).toBeVisible();
		await expect(page.getByRole("button", { name: "Filters", exact: true })).toBeHidden();
		await expect(filters.locator(".js-dialog-close i:visible")).toHaveText("right_panel_close");
		// it opened on its own, together with the page
		expect(await takeViewTransitions(page)).toEqual([]);

		await filters.getByRole("button", { name: "Close dialog", exact: true }).click();
		await expect(filters).toBeHidden();
		expect(await takeViewTransitions(page)).toEqual(["layout-transition"]);

		const open = page.getByRole("button", { name: "Filters", exact: true });
		await expect(open.locator("i:visible")).toHaveText("right_panel_open");
		await open.click();
		await expect(filters).toBeVisible();
		expect(await takeViewTransitions(page)).toEqual(["layout-transition"]);
	});

	// Rows reach into the side sheet's padding, so an ancestor that hides its horizontal overflow
	// cuts off their rounded corners and inner padding.
	test("shows the rows of versions and duplicates in full width", async ({ page }, testInfo) => {
		const duplicate = testInfo.outputPath("duplicate.txt");
		await copyFile(fixturePath("upload-alpha.txt"), duplicate);
		await createSpaceAndSelect(page, `E2E Rows ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));
		await uploadFileWithToolbar(page, duplicate);
		await page.getByRole("heading", { name: "duplicate.txt", exact: true }).first().click();
		const details = dockedSideSheet(page, "fileDetailsSideSheet");

		for (const tab of ["Versions", "Duplicates"]) {
			await details.getByRole("tab", { name: tab, exact: true }).click();
			await expect(details.getByRole("tab", { name: tab, exact: true }))
				.toHaveAttribute("aria-selected", "true");
			const row = details.getByRole("listitem").first();
			await expect(row).toBeVisible();
			const hiddenWidth = await row.evaluate((element) => {
				const bounds = element.getBoundingClientRect();
				let hidden = 0;
				const sheet = element.closest("dialog");
				for (let parent = element.parentElement!; parent !== sheet; parent = parent.parentElement!) {
					if (getComputedStyle(parent).overflowX === "visible") continue;
					const clip = parent.getBoundingClientRect();
					hidden = Math.max(hidden, clip.left - bounds.left, bounds.right - clip.right);
				}
				return hidden;
			});
			expect.soft(hiddenWidth, tab).toBeLessThan(1);

			// the last row of a long list can still be scrolled into the side sheet
			const hiddenHeight = await row.evaluate((element) => {
				const list = element.parentElement!;
				for (let i = 0; i < 30; i++) list.append(element.cloneNode(true));
				const body = list.closest(".js-scrollable-content-body")!;
				body.scrollTop = body.scrollHeight;
				return list.lastElementChild!.getBoundingClientRect().bottom
					- element.closest("dialog")!.getBoundingClientRect().bottom;
			});
			expect.soft(hiddenHeight, tab).toBeLessThan(1);
		}
	});

	test("does not animate with reduced motion", async ({ page }) => {
		await page.emulateMedia({ reducedMotion: "reduce" });
		await recordViewTransitions(page);
		await createSpaceAndSelect(page, `E2E Motion ${uniqueSuffix()}`);
		const filters = dockedSideSheet(page, "filtersDialog");
		await filters.getByRole("button", { name: "Close dialog", exact: true }).click();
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

		await page.locator(".js-detail").getByRole("link", { name: "Close preview", exact: true }).click();
		await expect(dockedSideSheet(page, "filtersDialog")).toBeVisible();
		await expect(page.locator(".js-side-sheet-placeholder")).toHaveCount(0);
		await expect(page.locator(".js-detail-content > *")).toHaveCount(0);
		await expect(page).toHaveURL(/side_sheet=filtersDialog/);
		expect(await takeViewTransitions(page)).toHaveLength(1);
	});
});
