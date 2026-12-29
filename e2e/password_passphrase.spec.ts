import { expect, test } from "@playwright/test";

import { confirmIdentity, loginPassword } from "./helpers";

const allowStateMutation = process.env.E2E_ALLOW_STATE_MUTATION === "1";
let password = loginPassword; // until a test sets a new one

test.describe("password and passphrase", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("shows mismatch validation for set password", async ({ page }) => {
		await page.goto("/dashboard/");
		const setPasswordLink = page.getByRole("link", { name: "Set password now" });
		test.skip(!(await setPasswordLink.count()), "Set-password task only appears for temporary-password accounts");

		await setPasswordLink.click();
		await page.getByRole("textbox", { name: "New password" }).fill("abcdefgh12345");
		await page.getByRole("textbox", { name: "Confirm password" }).fill("abcdefgh12346");
		await page.getByRole("button", { name: "Set password", exact: true }).click();

		await expect(page.getByText("Passwords do not match.")).toBeVisible();
		await expect(page.getByRole("heading", { name: "Set password" })).toBeVisible();
	});

	test("shows mismatch validation for passphrase", async ({ page }) => {
		await page.goto("/dashboard/system-settings/");
		await page.getByRole("link", { name: "Set passphrase" }).click();
		await page.getByRole("textbox", { name: "New passphrase", exact: true }).fill("passphrase-123");
		await page.getByRole("textbox", { name: "Confirm new passphrase" }).fill("passphrase-321");
		await confirmIdentity(page.getByRole("dialog"));
		await page.getByRole("button", { name: "Set passphrase" }).click();

		await expect(page.getByText("New passphrase does not match confirmation.")).toBeVisible();
		await expect(page.getByRole("heading", { name: "Set passphrase" })).toBeVisible();
	});

	test("returns focus to passphrase trigger after closing dialog", async ({ page }) => {
		await page.goto("/dashboard/system-settings/");
		const trigger = page.getByRole("link", { name: "Set passphrase" });
		await trigger.click();
		await page.getByRole("button", { name: "Close" }).click();

		await expect(trigger).toBeFocused();
	});

	test("set-password success removes no-password task", { tag: "@state" }, async ({ page }) => {
		test.skip(!allowStateMutation, "Enable E2E_ALLOW_STATE_MUTATION=1 to run state-mutation tests");

		await page.goto("/dashboard/");
		const setPasswordLink = page.getByRole("link", { name: "Set password now" });
		test.skip(!(await setPasswordLink.count()), "Set-password task only appears for temporary-password accounts");

		const newPassword = "ChangeMe1234";
		await setPasswordLink.click();
		await page.getByRole("textbox", { name: "New password" }).fill(newPassword);
		await page.getByRole("textbox", { name: "Confirm password" }).fill(newPassword);
		await page.getByRole("button", { name: "Set password", exact: true }).click();

		await expect(page.getByRole("link", { name: "Set password now" })).toHaveCount(0);
		password = newPassword;
	});

	test("passphrase success persists app status after reload", { tag: "@state" }, async ({ page }) => {
		test.skip(!allowStateMutation, "Enable E2E_ALLOW_STATE_MUTATION=1 to run state-mutation tests");

		await page.goto("/dashboard/system-settings/");
		await page.getByRole("link", { name: "Set passphrase" }).click();
		await page.getByRole("textbox", { name: "New passphrase", exact: true }).fill("demo-passphrase");
		await page.getByRole("textbox", { name: "Confirm new passphrase" }).fill("demo-passphrase");
		await confirmIdentity(page.getByRole("dialog"), password);
		// A reload before the response would cancel the request, so that nothing is saved.
		const savedResponse = page.waitForResponse((response) => response.url().includes("change-passphrase-cmd"));
		await page.getByRole("button", { name: "Set passphrase" }).click();
		expect((await savedResponse).ok()).toBe(true);
		await page.reload();

		await expect(page.getByText("The app is unlocked and protected by a passphrase.")).toBeVisible();
	});
});
