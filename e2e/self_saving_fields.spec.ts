import { expect, test } from "@playwright/test";

import { createSpaceAndSelect, fixturePath, openFileDetails, uniqueSuffix, uploadFileWithToolbar } from "./helpers";

test.describe("self-saving fields", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	// Saving a field reloads all fields. The reload after the first date must not reset the
	// second one, which is only sent after a delay.
	test("dates entered in quick succession are both saved", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Dates ${uniqueSuffix()}`, ["Contract"]);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));
		await page.getByRole("link", { name: "upload-alpha.txt" }).first().click();
		const details = await openFileDetails(page);
		const start = details.getByLabel("Start date", { exact: true });
		const end = details.getByLabel("End date", { exact: true });
		await details.getByText("Contract", { exact: true }).first().click();
		await expect(start).toBeVisible();
		// htmx binds the fields only after it settled
		await page.reload();
		await openFileDetails(page);

		const saved: (string | null)[] = [];
		page.on("response", (response) => {
			if (!response.url().includes("/set-file-property-cmd")) return;
			saved.push(new URLSearchParams(response.request().postData() ?? "").get("DateValue"));
		});
		await start.fill("2026-01-15");
		await page.waitForTimeout(700);
		await end.fill("2027-01-14");
		await expect.poll(() => saved).toEqual(["2026-01-15", "2027-01-14"]);

		await page.reload();
		await openFileDetails(page);
		await expect(start).toHaveValue("2026-01-15");
		await expect(end).toHaveValue("2027-01-14");
	});

	test("Escape closes the sort menu and returns focus to its button", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Escape ${uniqueSuffix()}`);
		const button = page.getByRole("button", { name: /sort/i }).first();
		await button.click();
		const menu = page.locator("menu:popover-open");
		await expect(menu).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(menu).toHaveCount(0);
		await expect(button).toBeFocused();
	});
});
