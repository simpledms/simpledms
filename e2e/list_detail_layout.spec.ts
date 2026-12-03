import { expect, test } from "@playwright/test";

import { createSpaceAndSelect, fixturePath, uniqueSuffix, uploadFileWithToolbar } from "./helpers";
import { openNavigation } from "./mcp_helpers";

test.describe("list-detail layout", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	// The expanded navigation rail and the Details side sheet leave too little width for the
	// file list beside the opened file. The file pane then takes the whole width, so that its
	// title stays readable.
	test("keeps the file title visible beside the expanded rail and Details", async ({ page }) => {
		await page.setViewportSize({ width: 1440, height: 1000 });
		await createSpaceAndSelect(page, `E2E Layout ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));
		await openNavigation(page);
		await page.getByRole("heading", { name: "upload-alpha.txt", exact: true }).first().click();
		await expect(page).toHaveURL(/side_sheet=fileDetailsSideSheet/);

		const title = page.locator("header").getByRole("heading", { name: "upload-alpha.txt", exact: true });
		await expect(title).toBeVisible();
		expect((await title.boundingBox())!.width).toBeGreaterThan(100);
	});
});
