import { expect, test, type Page } from "@playwright/test";

import { createSpaceAndSelect, fixturePath, uniqueSuffix } from "./helpers";

async function shareTarget(page: Page) {
	const manifestURL = await page.locator('link[rel="manifest"]').getAttribute("href");
	expect(manifestURL).toBeTruthy();
	const response = await page.request.get(manifestURL!);
	expect(response.ok()).toBeTruthy();
	const manifest = await response.json();
	expect(manifest.share_target).toMatchObject({
		method: "POST",
		enctype: "multipart/form-data",
	});
	const fileParam = manifest.share_target.params.files[0];
	expect(fileParam.name).toBe("file");
	return {
		action: new URL(manifest.share_target.action, page.url()).href,
		fileParamName: fileParam.name as string,
	};
}

async function attachSharedFile(
	page: Page,
	action: string,
	fileParamName: string,
) {
	await page.evaluate(({ action, fileParamName }) => {
		const form = document.createElement("form");
		form.method = "POST";
		form.enctype = "multipart/form-data";
		form.action = action;
		form.id = "native-share-form";
		const input = document.createElement("input");
		input.type = "file";
		input.name = fileParamName;
		form.append(input);
		document.body.append(form);
	}, { action, fileParamName });
	await page.locator('#native-share-form input[type="file"]').setInputFiles(fixturePath("upload-alpha.txt"));
}

async function chooseSpaceAndVerifyInbox(page: Page, spaceName: string) {
	await expect(page.getByText("Select Space", { exact: true })).toBeVisible();
	await page.getByRole("heading", { name: spaceName, exact: true }).click();
	await expect(page).toHaveURL(/\/space\/[^/]+\/inbox\/$/);
	await expect(page.getByRole("status").filter({ hasText: "Files uploaded." })).toBeVisible();
	await expect(page.getByRole("heading", { name: "upload-alpha.txt", exact: true })).toBeVisible();
}

test.describe("native file sharing", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });
	test.setTimeout(60_000);

	test("mobile share target uploads a file and opens it in the selected Inbox", async ({ page }) => {
		await page.setViewportSize({ width: 390, height: 844 });
		const spaceName = `E2E Native Share ${uniqueSuffix()}`;
		await createSpaceAndSelect(page, spaceName);
		const target = await shareTarget(page);
		await attachSharedFile(page, target.action, target.fileParamName);

		await Promise.all([
			page.waitForURL(/\/open-file\/select-space\//),
			page.locator("#native-share-form").evaluate((form: HTMLFormElement) => form.requestSubmit()),
		]);
		await chooseSpaceAndVerifyInbox(page, spaceName);
	});

	// Cross-site delivery with the production session cookie, and the redirect without it,
	// are tested on the server in TestNativeShareAcceptsTheSessionCookieIssuedAtSignIn and
	// TestNativeShareAuthenticationAndCrossOriginProtection. Playwright cannot model the fetch
	// metadata of an OS share navigation.
});
