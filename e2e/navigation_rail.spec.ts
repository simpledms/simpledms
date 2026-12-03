import { expect, test } from "@playwright/test";

import { goToSpaces } from "./helpers";

test.use({ storageState: "e2e/.auth/admin.json" });

// Setting up an htmx element must not search the whole document for navigation rail toggles.
// Pages with many elements, like an organization with hundreds of Spaces, otherwise take time
// quadratic in their size to load.
test("initializes the navigation rail per page, not per htmx element", async ({ page }) => {
	await page.addInitScript(() => {
		const counts = { toggleSearches: 0, processedElements: 0 };
		Object.assign(window, { navigationRailCounts: counts });
		const querySelectorAll = Document.prototype.querySelectorAll;
		Document.prototype.querySelectorAll = function (this: Document, selectors: string) {
			if (selectors.includes(".js-navigation-rail-toggle")) counts.toggleSearches++;
			return querySelectorAll.call(this, selectors);
		} as typeof querySelectorAll;
		document.addEventListener("htmx:afterProcessNode", () => counts.processedElements++);
	});

	await goToSpaces(page);
	await page.waitForLoadState("load");

	const counts = await page.evaluate(() =>
		(window as unknown as { navigationRailCounts: { toggleSearches: number; processedElements: number } })
			.navigationRailCounts,
	);
	expect(counts.processedElements).toBeGreaterThan(20);
	expect(counts.toggleSearches).toBeLessThan(5);
});
