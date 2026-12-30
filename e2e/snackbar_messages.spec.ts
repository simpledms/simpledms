import { expect, test } from "@playwright/test";

import {
	createSpaceAndSelect,
	openFileDetails,
	signIn,
	textFile,
	uniqueSuffix,
	uploadFileWithToolbar,
} from "./helpers";

test.describe("dialogs", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("a dialog closes when the user goes back", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Back ${uniqueSuffix()}`);
		await page.getByRole("link", { name: "Inbox", exact: true }).first().click();
		await expect(page).toHaveURL(/\/inbox\//);
		await page.getByRole("link", { name: "Files", exact: true }).first().click();
		await expect(page).toHaveURL(/\/browse\//);
		await page.getByRole("link", { name: /Create folder/ }).first().click();
		await expect(page.getByRole("dialog", { name: "Create folder" })).toBeVisible();
		await page.goBack();
		await expect(page).toHaveURL(/\/inbox\//);
		await expect(page.getByRole("dialog")).toHaveCount(0);
	});

	test("Back and Forward show the page of the address", async ({ page }) => {
		await page.setViewportSize({ width: 1440, height: 900 });
		await createSpaceAndSelect(page, `E2E History ${uniqueSuffix()}`);
		const heading = page.locator("header").first();
		await page.getByRole("link", { name: "Trash", exact: true }).first().click();
		await expect(page).toHaveURL(/\/trash\//);
		await page.getByRole("link", { name: "Inbox", exact: true }).first().click();
		await expect(page).toHaveURL(/\/inbox\//);
		await uploadFileWithToolbar(page, textFile("history.txt"));
		await page.getByRole("link", { name: "history.txt" }).first().click();
		await expect(page.locator("#details > header")).toContainText("history.txt");
		await openFileDetails(page);
		await page.getByRole("link", { name: "Files", exact: true }).first().click();
		await expect(page).toHaveURL(/\/browse\//);
		await expect(heading).toBeVisible();
		await page.goBack();
		await expect(page).toHaveURL(/\/inbox\/./);
		await expect(page.locator("#details > header")).toContainText("history.txt");
		await page.goForward();
		await expect(page).toHaveURL(/\/browse\//);
		await expect(page.locator("#details > header")).toHaveCount(0);
		await page.goBack();
		await expect(page.locator("#details > header")).toContainText("history.txt");
	});

	test("the details can be closed on a phone after going back", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Phone ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, textFile("phone.txt"));
		await page.setViewportSize({ width: 390, height: 844 });
		await page.getByRole("link", { name: "phone.txt" }).first().click();
		const details = await openFileDetails(page);
		await details.getByRole("tab", { name: "Tags" }).click();
		await expect(page).toHaveURL(/tab=tags/);
		await details.getByRole("tab", { name: "Notes" }).click();
		await expect(page).toHaveURL(/tab=notes/);
		await page.goBack();
		await expect(page).toHaveURL(/tab=tags/);
		await expect(details.getByRole("tab", { name: "Tags", selected: true })).toBeVisible();
		await details.getByRole("link", { name: /^Close/ }).or(details.getByRole("button", { name: /^Close/ })).first().click();
		await expect(details).toBeHidden();
		await expect(page.locator("#details > header")).toContainText("phone.txt");
	});
});

test("a reload does not repeat the result of an SSO sign-in", async ({ page }) => {
	const message = page.getByText("SSO sign-in failed. Please try again.");
	await page.goto("/?sso=failed");
	await expect(message).toBeVisible();
	await page.reload();
	await expect(page.getByRole("heading", { name: "Sign in", exact: true })).toBeVisible();
	await expect(message).toHaveCount(0);
});

test("the page after a redirect shows the message of the action", async ({ page }) => {
	await signIn(page);
	await expect(page.getByRole("status").filter({ hasText: "Signed in." })).toBeVisible();
	await page.reload();
	await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
	await expect(page.getByText("Signed in.")).toHaveCount(0);
});

test.describe("signed in", () => {
	// wide enough for the list and the details of a file
	test.use({ storageState: "e2e/.auth/admin.json", viewport: { width: 1920, height: 1080 } });

	// The details of the next file replace those of the first one in place.
	test("messages are shown for every opened file", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Messages ${uniqueSuffix()}`, ["Contract"]);
		await uploadFileWithToolbar(page, [textFile("first.txt"), textFile("second.txt")]);
		for (const name of ["first.txt", "second.txt"]) {
			await page.getByRole("link", { name }).first().click();
			await expect(page.locator("#details > header")).toContainText(name);
			const details = await openFileDetails(page);
			await details.getByText("Contract", { exact: true }).first().click();
			const message = page.getByRole("status").filter({ hasText: "Document type selected." });
			await expect(message).toBeVisible();
			await message.click();
			await expect(message).toHaveCount(0);
		}
	});

	// On narrow windows, the details cover the page, so a message must appear in them.
	test("messages are shown above the details", async ({ page }) => {
		await page.setViewportSize({ width: 800, height: 900 });
		await createSpaceAndSelect(page, `E2E Messages ${uniqueSuffix()}`, ["Contract"]);
		await uploadFileWithToolbar(page, textFile("narrow.txt"));
		await page.getByRole("link", { name: "narrow.txt" }).first().click();
		const details = await openFileDetails(page);
		await details.getByText("Contract", { exact: true }).first().click();
		const message = page.getByRole("status").filter({ hasText: "Document type selected." });
		await expect(message).toBeVisible();
		// the page behind the details does not react to clicks
		await message.click();
		await expect(message).toHaveCount(0);
	});

	test("an unreachable server is reported as an error", async ({ page, context }) => {
		await createSpaceAndSelect(page, `E2E Offline ${uniqueSuffix()}`);
		await context.setOffline(true);
		await page.getByRole("link", { name: "Create folder", exact: true }).first().click();
		await expect(page.getByRole("alert")).toContainText("SimpleDMS could not be reached.");
		await context.setOffline(false);
	});
});
