import { expect, test } from "@playwright/test";

import {
	confirmIdentity,
	createSpaceAndSelect,
	expandMenu,
	goToSpaces,
	goToUsers,
	loginEmail,
	openCreateSpaceDialog,
	openCreateUserDialog,
	rememberSpaceToCreate,
	selectOptionByLabel,
	uniqueSuffix,
} from "./helpers";

test.describe("users and spaces management", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("renders manage-users page with add action and current user", async ({ page }) => {
		await goToUsers(page);
		await expect(page.getByRole("heading", { name: "Users", exact: true })).toBeVisible();
		await expect(page.getByRole("link", { name: /Create user/ }).first()).toBeVisible();
		await expect(page.getByText(loginEmail)).toBeVisible();
	});

	test("rejects invalid email in create-user form", async ({ page }) => {
		await goToUsers(page);
		await openCreateUserDialog(page);

		const emailInput = page.getByRole("textbox", { name: "Email" });
		await emailInput.fill("not-an-email");
		await page.getByRole("button", { name: "Create", exact: true }).click();

		await expect(page.getByRole("heading", { name: "Create user" })).toBeVisible();
		await expect(emailInput).toHaveValue("not-an-email");
		expect(await emailInput.evaluate((element) => (element as HTMLInputElement).checkValidity())).toBeFalsy();
	});

	test("creates user with unique email and selected role", async ({ page }) => {
		const suffix = uniqueSuffix();
		const userEmail = `playwright.user.${suffix}@example.com`;

		await goToUsers(page);
		await openCreateUserDialog(page);
		await selectOptionByLabel(page.getByRole("combobox", { name: "Role" }), "Owner");
		await page.getByRole("textbox", { name: "Email" }).fill(userEmail);
		await page.getByRole("textbox", { name: "First name" }).fill("Playwright");
		await page.getByRole("textbox", { name: "Last name" }).fill("Owner");
		await selectOptionByLabel(page.getByRole("combobox", { name: "Language" }), "English");
		await confirmIdentity(page.getByRole("dialog").filter({ hasText: "Create user" }));
		await page.getByRole("button", { name: "Create", exact: true }).click();

		await expect(page.getByText(userEmail)).toBeVisible();
	});

	test("prevents creating duplicate user email", async ({ page }) => {
		await goToUsers(page);
		await openCreateUserDialog(page);
		await page.getByRole("textbox", { name: "Email" }).fill(loginEmail);
		await page.getByRole("button", { name: "Create", exact: true }).click();

		await expect(page.getByRole("heading", { name: "Create user" })).toBeVisible();
		await expect(page.getByText(loginEmail)).toHaveCount(1);
	});

	test("requires name in create-space form", async ({ page }) => {
		await goToSpaces(page);
		await openCreateSpaceDialog(page);
		await expect(page.getByRole("textbox", { name: "Name" })).toBeFocused();
		await page.getByRole("button", { name: "Create", exact: true }).click();

		await expect(page.getByRole("heading", { name: "Create Space" })).toBeVisible();
		await expect(page.getByRole("textbox", { name: "Name" })).toBeFocused();
	});

	test("a long word in a Space name stays inside the card and the menu", async ({ page }) => {
		const spaceName = "Rechnungswesenabteilungsunterlagen".repeat(5) + uniqueSuffix().replace(/\W/g, "");
		await createSpaceAndSelect(page, spaceName);

		const menu = page.getByRole("menu").filter({ visible: true });
		await expandMenu(page.getByRole("button", { name: "Main menu", exact: true }).first());
		await page.getByRole("button", { name: "Switch section", exact: true }).first().click();
		await expect(menu).toBeVisible();
		const menuBox = (await menu.boundingBox())!;
		expect(menuBox.x + menuBox.width).toBeLessThanOrEqual(page.viewportSize()!.width);

		await page.goto(page.url().replace(/\/space\/.*/, "/spaces/"));
		const heading = page.getByRole("heading", { name: spaceName, exact: true });
		await expect(heading).toBeVisible();
		expect(await heading.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
	});

	test("creates a space with selected document types", async ({ page }) => {
		const spaceName = `E2E Space ${uniqueSuffix()}`;

		await goToSpaces(page);
		await openCreateSpaceDialog(page);
		await page.getByRole("textbox", { name: "Name" }).fill(spaceName);
		await page.getByRole("checkbox", { name: "Add me as space owner" }).check();
		await page.getByRole("checkbox", { name: "Invoice" }).check();
		await page.getByRole("checkbox", { name: "Receipt" }).check();
		rememberSpaceToCreate(page, spaceName);
		await page.getByRole("button", { name: "Create", exact: true }).click();

		await expect(page.getByRole("heading", { name: spaceName })).toBeVisible();
		await expect(page.getByRole("heading", { name: "No Spaces available yet." })).toHaveCount(0);
		await page
			.getByRole("link")
			.filter({ has: page.getByRole("heading", { name: spaceName, exact: true }) })
			.click();
		// wide screens open the Filters side sheet by default, which adds side_sheet to the query
		await expect(page).toHaveURL(/\/space\/[^/]+\/browse\/(\?.*)?$/);
		await page.goto(page.url().replace(/\/browse\/(\?.*)?$/, "/document-types/"));

		await expect(page).toHaveURL(/\/space\/[^/]+\/document-types\/$/);
		await expect(page.getByRole("heading", { name: "Invoice" })).toBeVisible();
		await expect(page.getByRole("heading", { name: "Receipt" })).toBeVisible();
		await expect(page.getByRole("heading", { name: "Contract" })).toHaveCount(0);
	});

	test("allows creating a space with owner toggle off", async ({ page }) => {
		const spaceName = `No-owner ${uniqueSuffix()}`;

		await goToSpaces(page);
		await openCreateSpaceDialog(page);
		await page.getByRole("textbox", { name: "Name" }).fill(spaceName);
		const ownerToggle = page.getByRole("checkbox", { name: "Add me as space owner" });
		await ownerToggle.uncheck();
		await expect(ownerToggle).not.toBeChecked();
		rememberSpaceToCreate(page, spaceName);
		await page.getByRole("button", { name: "Create", exact: true }).click();

		const card = page
			.getByRole("link")
			.filter({ has: page.getByRole("heading", { name: spaceName, exact: true }) });
		await expect(card).toHaveCount(1);
	});
});
