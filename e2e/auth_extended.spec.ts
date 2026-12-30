import { expect, test } from "@playwright/test";
import { loginEmail, loginPassword } from "./helpers";

test("supports keyboard flow on sign in form", async ({ page }) => {
	await page.goto("/");
	await page.getByRole("textbox", { name: "Email" }).fill(loginEmail);
	await page.keyboard.press("Tab");
	await expect(page.getByRole("textbox", { name: "Password" })).toBeFocused();
	await page.keyboard.type(loginPassword);
	await expect(page.getByRole("textbox", { name: "Password" })).toHaveValue(loginPassword);
	await expect(page.getByRole("button", { name: "Sign in", exact: true })).toBeVisible();
});

for (const name of ["Sign in with SSO", "Forgot password?", "Use backup code"]) {
	test(`presets the email from the sign in form in "${name}"`, async ({ page }) => {
		const dialog = page.getByRole("dialog");
		const dialogEmail = dialog.getByRole("textbox", { name: "Email" });

		await page.goto("/");
		const formEmail = page.getByRole("textbox", { name: "Email" });
		for (const email of ["", "first@example.com", "second@example.com"]) {
			await formEmail.fill(email);
			await page.getByRole("link", { name }).click();
			await expect(dialogEmail).toHaveValue(email);
			await dialog.getByRole("button", { name: "Close" }).click();
			await expect(dialog).toHaveCount(0);
		}
	});
}

test("starts typing into the email field of the sign in form", async ({ page }) => {
	await page.goto("/");
	await expect(page.getByRole("textbox", { name: "Email" })).toBeFocused();
});

test("shows the title and the button of a dialog on a phone", async ({ page }) => {
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto("/");
	await page.getByRole("link", { name: "Use backup code" }).click();
	const dialog = page.getByRole("dialog");
	const title = dialog.getByRole("heading", { name: "Sign in with backup code" });
	await expect(title).toBeVisible();
	const isCut = (element: Element) =>
		element.scrollWidth > element.clientWidth || element.scrollHeight > element.clientHeight;
	expect(await title.evaluate(isCut)).toBe(false);
	const submit = await dialog.getByRole("button", { name: "Sign in", exact: true }).boundingBox();
	expect(submit?.height).toBeLessThanOrEqual(40);
});

test.describe("authenticated extended", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("shows sign out action in main menu", async ({ page }) => {
		await page.goto("/dashboard/");
		await page.getByRole("button", { name: "menu" }).click();
		await expect(page.getByRole("link", { name: "Sign out", exact: true })).toBeVisible();
	});

	test("opens passphrase dialog only once", async ({ page }) => {
		await page.goto("/dashboard/system-settings/");
		await page.getByRole("link", { name: "Set passphrase" }).click();
		await expect(page.getByRole("heading", { name: "Set passphrase" })).toHaveCount(1);
		await expect(page.getByRole("textbox", { name: "Confirm new passphrase" })).toHaveCount(1);
	});
});

test.describe("mobile viewport", () => {
	test.use({
		storageState: "e2e/.auth/admin.json",
		viewport: { width: 390, height: 844 },
	});

	test("shows dashboard and menu controls on mobile", async ({ page }) => {
		await page.goto("/dashboard/");
		// the Spaces search replaces the app bar headline on small screens
		await expect(page).toHaveTitle(/^Dashboard \| SimpleDMS$/);
		await expect(page.getByRole("searchbox", { name: "Search Spaces" })).toBeVisible();
		await expect(page.getByRole("button", { name: "menu" })).toBeVisible();
		await page.getByRole("button", { name: "menu" }).click();
		// Spaces are chosen through the section selector of the expanded rail
		await expect(page.getByRole("button", { name: "Switch section", exact: true })).toBeVisible();
	});
});
