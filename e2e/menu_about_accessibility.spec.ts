import { expect, test } from "@playwright/test";

import { expandMenu, expectVisibleMenuEntries, goToSpaces, goToUsers, signIn } from "./helpers";

test.describe("menu, about, and access control", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("shows core menu entries on dashboard, users, and spaces", async ({ page }) => {
		await page.goto("/dashboard/");
		await expectVisibleMenuEntries(page, ["Organization", "Sign out", "About SimpleDMS"]);

		await goToUsers(page);
		await expectVisibleMenuEntries(page, ["Organization", "Sign out", "About SimpleDMS"]);

		await goToSpaces(page);
		await expectVisibleMenuEntries(page, ["Organization", "Sign out", "About SimpleDMS"]);
	});

	test("renders about page legal and attribution links", async ({ page }) => {
		await page.goto("/pages/about/");

		await expect(page).toHaveURL(/\/pages\/about\/$/);
		await expect(page.getByRole("heading", { name: "About SimpleDMS" })).toBeVisible();
		await expect(page.getByRole("link", { name: "simpledms.eu", exact: true })).toBeVisible();
		await expect(page.getByRole("link", { name: "simpledms.ch" })).toBeVisible();
		await expect(page.getByRole("link", { name: "https://github.com/simpledms/simpledms" })).toBeVisible();
		await expect(page.getByRole("heading", { name: "License", exact: true })).toBeVisible();
	});
});

test("the expanded navigation rail loads Montserrat Bold for the SimpleDMS name", async ({ page }) => {
	await page.goto("/");
	const rail = page.locator("#navigationRailAndBar");
	await expandMenu(rail.getByRole("button", { name: "Main menu", exact: true }));
	const name = rail.getByText("SimpleDMS", { exact: true });
	await expect(name).toBeVisible();

	// A computed weight of 700 alone also passes when the browser synthesizes bold.
	const faces = await name.evaluate(async element => {
		const style = getComputedStyle(element);
		const fonts = await document.fonts.load(
			`${style.fontWeight} ${style.fontSize} ${style.fontFamily}`, element.innerText,
		);
		return fonts.map(font => [font.family, font.weight]);
	});
	expect(faces).toContainEqual(["Montserrat", "700"]);
});

test("shows Powered by SimpleDMS link on sign-in page", async ({ page }) => {
	await page.goto("/");
	await expect(page.getByRole("link", { name: "Powered by SimpleDMS" })).toBeVisible();
});

test("sign-out blocks protected routes", async ({ page }) => {
	await signIn(page);
	await page.request.post("/-/auth/sign-out-cmd");
	await page.goto("/");
	await expect(page).toHaveURL(/\/$/);
	await expect(page.getByRole("heading", { name: "Sign in", exact: true })).toBeVisible();

	await page.goto("/dashboard/");
	await expect(page).toHaveURL(/\/$/);
	await expect(page).toHaveTitle(/Sign in \| SimpleDMS/);
});
