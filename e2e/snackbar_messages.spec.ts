import { expect, test } from "@playwright/test";

import { createSpaceAndSelect, signIn, uniqueSuffix } from "./helpers";

test("the page after a redirect shows the message of the action", async ({ page }) => {
	await signIn(page);
	await expect(page.getByRole("status").filter({ hasText: "Signed in." })).toBeVisible();
	await page.reload();
	await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
	await expect(page.getByText("Signed in.")).toHaveCount(0);
});

test.describe("signed in", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("an unreachable server is reported as an error", async ({ page, context }) => {
		await createSpaceAndSelect(page, `E2E Offline ${uniqueSuffix()}`);
		await context.setOffline(true);
		await page.getByRole("link", { name: "Create folder", exact: true }).first().click();
		await expect(page.getByRole("alert")).toContainText("SimpleDMS could not be reached.");
		await context.setOffline(false);
	});
});
