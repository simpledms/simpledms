import { expect, test } from "@playwright/test";

import { selectNavigationSection } from "./helpers";

test("redirects unauthenticated users to sign in", async ({ page }) => {
	await page.goto("/dashboard/");
	await expect(page).toHaveTitle(/Sign in \| SimpleDMS/);
	await expect(page.getByRole("heading", { name: "Sign in", exact: true })).toBeVisible();
});

test.describe("authenticated smoke", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("shows dashboard tasks", async ({ page }) => {
		await page.goto("/dashboard/");
		await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
		// await expect(page.getByRole("heading", { name: "Open tasks" })).toBeVisible(); // only shown for new accounts
		// owners see the first-Space card until the organization has a Space, then its Space cards
		await expect(page.getByRole("heading", { name: "Spaces", exact: true })).toBeVisible();
		await expect(
			page.getByRole("heading", { name: "Create your first Space" })
				.or(page.getByRole("button", { name: "Actions", exact: true }))
				.first(),
		).toBeVisible();
		await expect(page.getByRole("link", { name: "Users", exact: true })).toBeVisible();

		// the passphrase is set in the System section's settings
		await page.getByRole("link", { name: /^System\b/ }).click();
		await expect(page).toHaveURL(/\/dashboard\/system\/$/);
		await page.getByRole("button", { name: "Main menu", exact: true }).first().click();
		await page.getByRole("link", { name: "Settings", exact: true }).click();
		await expect(page).toHaveURL(/\/dashboard\/system-settings\/$/);
		await expect(page.getByRole("link", { name: "Set passphrase" })).toBeVisible();
	});

	/* only there for new accounts
	test("opens and closes set password dialog", async ({ page }) => {
		await page.goto("/dashboard/");
		await page.getByRole("link", { name: "Set password now" }).click();
		await expect(page.getByRole("heading", { name: "Set password" })).toBeVisible();
		await expect(page.getByRole("textbox", { name: "New password" })).toBeVisible();
		await expect(page.getByRole("textbox", { name: "Confirm password" })).toBeVisible();
		await page.getByRole("button", { name: "Close" }).click();
		await expect(page.getByRole("heading", { name: "Set password" })).toBeHidden();
	});
	*/

	test("opens and closes passphrase dialog", async ({ page }) => {
		await page.goto("/dashboard/system-settings/");
		await page.getByRole("link", { name: "Set passphrase" }).click();
		await expect(page.getByRole("heading", { name: "Set passphrase" })).toBeVisible();
		// there is no passphrase yet
		await expect(page.getByRole("textbox", { name: /Current passphrase/ })).toHaveCount(0);
		await expect(page.getByRole("textbox", { name: "New passphrase", exact: true })).toBeVisible();
		await expect(page.getByRole("textbox", { name: "Confirm new passphrase" })).toBeVisible();
		await page.getByRole("button", { name: "Close" }).click();
		await expect(page.getByRole("heading", { name: "Set passphrase" })).toBeHidden();
	});

	test("navigates to spaces page and shows empty state", async ({ page }) => {
		// the dashboard is the organization's page, so start from another section
		await page.goto("/dashboard/account/");
		await page.getByRole("button", { name: "menu" }).click();
		await selectNavigationSection(page, "Organization");
		await expect(page).toHaveURL(/\/org\/[^/]+\/spaces\/$/);
		await expect(page.getByRole("heading", { name: /Spaces/ })).toBeVisible();
		// also part of the empty state
		await expect(page.getByRole("link", { name: "Create Space", exact: true }).first()).toBeVisible();
	});
});
