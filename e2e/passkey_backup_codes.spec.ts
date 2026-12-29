import { expect, test } from "@playwright/test";

import { confirmIdentity } from "./helpers";

test.use({ storageState: "e2e/.auth/admin.json" });

// After a passkey setup that the organization requires, the account update leads to another page.
// Backup codes are shown only once, so the update has to wait until the user closed them.
test("backup codes stay open until the user closes them", async ({ page }) => {
	const devTools = await page.context().newCDPSession(page);
	await devTools.send("WebAuthn.enable");
	await devTools.send("WebAuthn.addVirtualAuthenticator", {
		options: {
			protocol: "ctap2",
			transport: "internal",
			hasResidentKey: true,
			hasUserVerification: true,
			isUserVerified: true,
			automaticPresenceSimulation: true,
		},
	});
	// The server does not take part, because a real passkey would turn off the password of the
	// shared account.
	await page.route("**/-/auth/passkey-register-begin-cmd", (route) => route.fulfill({
		json: {
			challengeId: "test",
			options: {
				publicKey: {
					challenge: "dGVzdA",
					rp: { name: "SimpleDMS" },
					user: { id: "dGVzdA", name: "test", displayName: "Test" },
					pubKeyCredParams: [{ type: "public-key", alg: -7 }],
				},
			},
		},
	}));
	await page.route("**/-/auth/passkey-register-finish-cmd", (route) => route.fulfill({
		json: { recoveryCodesToken: "test" },
	}));
	await page.route("**/-/auth/passkey-recovery-codes-dialog**", (route) => route.fulfill({
		contentType: "text/html",
		body: '<dialog id="passkeyRecoveryCodesDialog" open>ABCD-1234</dialog>',
	}));

	await page.goto("/dashboard/");
	await page.evaluate(() => {
		document.body.addEventListener("accountUpdated", () => {
			document.body.dataset.isAccountUpdated = "true";
		});
		const { simpledmsPasskeyRegister } = window as unknown as {
			simpledmsPasskeyRegister: (name: string) => Promise<void>;
		};
		void simpledmsPasskeyRegister("Test passkey");
	});

	const backupCodes = page.locator("#passkeyRecoveryCodesDialog");
	const body = page.locator("body");
	await expect(backupCodes).toBeVisible();
	await expect(body).not.toHaveAttribute("data-is-account-updated");
	await backupCodes.evaluate((dialog: HTMLDialogElement) => dialog.close());
	await expect(body).toHaveAttribute("data-is-account-updated", "true");
});

// A second attempt would use up another passkey response or fail with the same backup code, and show
// an error although the first attempt works.
test("a double click registers a passkey only once", async ({ page }) => {
	let attempts = 0;
	await page.route("**/-/auth/passkey-register-begin-cmd", async (route) => {
		attempts++;
		await new Promise((resolve) => setTimeout(resolve, 500));
		await route.fulfill({ status: 403, json: { message: "Refused by the test." } });
	});

	await page.goto("/dashboard/account/");
	await page.getByRole("link", { name: "Register passkey" }).first().click();
	const dialog = page.getByRole("dialog").filter({ hasText: "Register passkey" });
	await confirmIdentity(dialog);
	const submit = dialog.getByRole("button", { name: "Register passkey", exact: true });
	await submit.dblclick();
	await expect(dialog.getByText("Refused by the test.").first()).toBeVisible();
	expect(attempts).toBe(1);

	// The dialog keeps the values for another attempt.
	await submit.click();
	await expect.poll(() => attempts).toBe(2);
});
