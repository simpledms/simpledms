import { expect, test, type Page } from "@playwright/test";
import { readFileSync } from "node:fs";

import {
	confirmIdentity, createSpaceAndSelect, goToUsers, loginEmail, openCreateUserDialog, selectOptionByLabel,
	uniqueSuffix,
} from "./helpers";
import { createMCPCredential, openCreateMCPCredential, openMCPCredentials, selectSpace } from "./mcp_helpers";

const allowStateMutation = process.env.E2E_ALLOW_STATE_MUTATION === "1";

const authenticator = {
	protocol: "ctap2",
	transport: "internal",
	hasResidentKey: true,
	hasUserVerification: true,
	isUserVerified: true,
	automaticPresenceSimulation: true,
} as const;

async function openCredentialForm(page: Page, spaceName: string) {
	await openMCPCredentials(page);
	const form = await openCreateMCPCredential(page);
	await form.getByRole("textbox", { name: "Client label", exact: true }).fill(`Client ${uniqueSuffix()}`);
	await selectSpace(form, spaceName);
	return form;
}

function createdSecret(page: Page) {
	return page.getByRole("dialog").filter({ hasText: "MCP credential created" })
		.getByRole("link", { name: /^sdmcp_/ });
}

test.describe("identity confirmation", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("a wrong password keeps the entered values", async ({ page }) => {
		const spaceName = `E2E Confirm ${uniqueSuffix()}`;
		await createSpaceAndSelect(page, spaceName);
		const form = await openCredentialForm(page, spaceName);
		await form.locator("input[type=password]").fill("not the password");
		await form.getByRole("button", { name: "Create", exact: true }).click();
		await expect(page.getByText("The password is wrong.")).toBeVisible();

		await createMCPCredential(form);
		await expect(createdSecret(page)).toBeVisible();
		// It would look as if the second attempt had failed too.
		await expect(page.getByText("The password is wrong.")).toHaveCount(0, { timeout: 2000 });
	});

	test("editing a user needs the password only to make an owner", async ({ page }) => {
		const email = `playwright.edit.${uniqueSuffix()}@example.com`;
		await goToUsers(page);
		await openCreateUserDialog(page);
		const creation = page.getByRole("dialog").filter({ hasText: "Create user" });
		await selectOptionByLabel(creation.getByRole("combobox", { name: "Role" }), "User");
		await creation.getByRole("textbox", { name: "Email" }).fill(email);
		await creation.getByRole("textbox", { name: "First name" }).fill("Playwright");
		await creation.getByRole("textbox", { name: "Last name" }).fill("Member");
		await selectOptionByLabel(creation.getByRole("combobox", { name: "Language" }), "English");
		await confirmIdentity(creation);
		await creation.getByRole("button", { name: "Create", exact: true }).click();

		const user = page.getByRole("listitem").filter({ hasText: email });
		await user.getByRole("button", { name: "Actions", exact: true }).click();
		await user.getByRole("menu").getByText("Edit", { exact: true }).click();
		const dialog = page.getByRole("dialog").filter({ hasText: "Edit user" });
		const password = dialog.locator("input[type=password]");
		const role = dialog.getByRole("combobox", { name: "Role" });

		await expect(password).toBeHidden();
		await selectOptionByLabel(role, "Owner");
		await expect(password).toBeVisible();
		await expect(password).toBeEnabled();
		await selectOptionByLabel(role, "User");
		await expect(password).toBeHidden();
		await expect(password).toBeDisabled();
	});

	test("admins read why no backup codes were created for a user", async ({ page }) => {
		await page.goto("/dashboard/system-settings/");
		await page.getByRole("link", { name: "Create backup codes" }).or(
			page.getByRole("button", { name: "Create backup codes" }),
		).first().click();
		const dialog = page.getByRole("dialog").filter({ hasText: "Create backup codes for a user" });
		await dialog.getByRole("textbox", { name: "Email" }).fill("nobody@example.com");
		await confirmIdentity(dialog);
		await dialog.getByRole("button", { name: "Create", exact: true }).click();

		await expect(page.getByText("Account not found.")).toBeVisible();
		await expect(dialog.getByRole("textbox", { name: "Email" })).toHaveValue("nobody@example.com");
	});

	// A passkey turns off the password of the shared account until it is deleted again.
	test("a passkey confirms each action", { tag: "@state" }, async ({ page }) => {
		test.skip(!allowStateMutation, "Enable E2E_ALLOW_STATE_MUTATION=1 to run state-mutation tests");

		const devTools = await page.context().newCDPSession(page);
		await devTools.send("WebAuthn.enable");
		const { authenticatorId } = await devTools.send("WebAuthn.addVirtualAuthenticator", { options: authenticator });
		const spaceName = `E2E Passkey ${uniqueSuffix()}`;
		await createSpaceAndSelect(page, spaceName);

		await page.goto("/dashboard/account/");
		await page.getByRole("link", { name: "Register passkey" }).first().click();
		const register = page.getByRole("dialog").filter({ hasText: "Register passkey" });
		await register.getByRole("textbox", { name: "Name" }).fill("E2E passkey");
		await confirmIdentity(register);
		await register.getByRole("button", { name: "Register passkey", exact: true }).click();
		const backupCodes = page.locator("#passkeyRecoveryCodesDialog");
		await expect(backupCodes).toBeVisible();
		await backupCodes.getByRole("button", { name: /Close/ }).last().click();
		await expect(register).toBeHidden();

		const form = await openCredentialForm(page, spaceName);
		await expect(form.locator("input[type=password]")).toHaveCount(0);
		// The user cancels the request of the browser: nothing is sent, and the values stay.
		await devTools.send("WebAuthn.setUserVerified", { authenticatorId, isUserVerified: false });
		await form.getByRole("button", { name: "Create", exact: true }).click();
		await expect(page.getByText(/Passkey confirmation/)).toBeVisible();
		await devTools.send("WebAuthn.setUserVerified", { authenticatorId, isUserVerified: true });
		await form.getByRole("button", { name: "Create", exact: true }).click();
		await expect(createdSecret(page)).toBeVisible();

		await page.goto("/dashboard/account/");
		await page.getByRole("link", { name: "Regenerate backup codes" }).first().click();
		await page.getByRole("dialog").getByRole("button", { name: "Regenerate", exact: true }).click();
		await expect(backupCodes).toBeVisible();
		const backupCode = (await backupCodes.getByRole("textbox").inputValue()).split("\n")[0];

		// The codes are shown only once and have to be saved, on a phone too.
		await page.keyboard.press("Escape");
		await page.keyboard.press("Escape");
		await page.mouse.click(5, 5);
		await expect(backupCodes).toBeVisible();
		await page.setViewportSize({ width: 390, height: 844 });
		const [download] = await Promise.all([
			page.waitForEvent("download"),
			backupCodes.getByRole("button", { name: "Download", exact: true }).click(),
		]);
		const savedCodes = readFileSync(await download.path(), "utf8");
		expect(savedCodes).toContain(backupCode);
		expect(savedCodes).toContain(loginEmail); // needed to sign in with a code
		await page.evaluate(() => {
			// The print dialog of the browser would block the test.
			new MutationObserver(([change]) => {
				const frame = change.addedNodes[0] as HTMLIFrameElement;
				if (frame.contentWindow) frame.contentWindow.print = () => {};
			}).observe(document.body, { childList: true });
		});
		await backupCodes.getByRole("button", { name: "Print codes", exact: true }).click();
		await expect(page.locator("iframe").contentFrame().getByText("SimpleDMS backup codes")).toHaveCount(1);
		await page.setViewportSize({ width: 1280, height: 720 });
		await backupCodes.getByRole("button", { name: /Close/ }).last().click();
		await expect(backupCodes).toBeHidden();

		// Users who lost their device register a new one with a backup code.
		await devTools.send("WebAuthn.removeVirtualAuthenticator", { authenticatorId });
		const { authenticatorId: newAuthenticatorId } = await devTools.send(
			"WebAuthn.addVirtualAuthenticator", { options: authenticator },
		);
		await page.getByRole("link", { name: "Register passkey" }).first().click();
		await register.getByRole("textbox", { name: "Name" }).fill("E2E new device");
		await register.getByRole("button", { name: "Use a backup code instead" }).click();
		await register.getByRole("textbox", { name: "Backup code" }).fill(backupCode);
		// The code still works after the user cancels the request of the browser.
		await devTools.send("WebAuthn.setUserVerified", {
			authenticatorId: newAuthenticatorId, isUserVerified: false,
		});
		await register.getByRole("button", { name: "Register passkey", exact: true }).click();
		await expect(register.getByText(/Passkey registration/).first()).toBeVisible();
		await devTools.send("WebAuthn.setUserVerified", {
			authenticatorId: newAuthenticatorId, isUserVerified: true,
		});
		await register.getByRole("button", { name: "Register passkey", exact: true }).click();
		await backupCodes.getByRole("button", { name: /Close/ }).last().click();
		await expect(page.getByRole("heading", { name: "E2E new device" })).toBeVisible();

		for (const name of ["E2E passkey", "E2E new device"]) {
			const passkey = page.getByRole("heading", { name, exact: true });
			await passkey.locator("xpath=ancestor::*[.//button][1]").getByRole("button").click();
			await page.getByRole("menuitem", { name: "Delete" }).or(page.getByRole("link", { name: "Delete" }))
				.filter({ visible: true }).click();
			const deletion = page.getByRole("dialog").filter({ hasText: "Delete passkey" });
			await deletion.getByRole("button", { name: "Delete", exact: true }).click();
			await expect(passkey).toHaveCount(0);
			await expect(deletion).toBeHidden();
		}
		await expect((await openCredentialForm(page, spaceName)).locator("input[type=password]")).toBeVisible();
	});
});
