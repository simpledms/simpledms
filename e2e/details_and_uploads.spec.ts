import { expect, test, type Page } from "@playwright/test";

import {
	createSpaceAndSelect,
	openFileDetails,
	openFiltersTab,
	textFile,
	uniqueSuffix,
	uploadFileWithToolbar,
} from "./helpers";

async function delayRequests(page: Page, path: string, ms: number) {
	await page.route(path, async (route) => {
		await new Promise((resolve) => setTimeout(resolve, ms));
		await route.continue();
	});
}

async function chooseInContextMenu(page: Page, fileName: string, action: string) {
	const row = page.getByRole("listitem").filter({
		has: page.getByRole("heading", { name: fileName, exact: true }),
	});
	await row.click({ button: "right" });
	await row.getByText(action, { exact: true }).click();
}

async function uploadAndCloseDialog(page: Page, fileName: string) {
	await page.getByRole("link", { name: /Upload file/ }).first().click();
	const dialog = page.getByRole("dialog").filter({ hasText: "File upload" });
	const isSent = page.waitForRequest("**/upload-file-cmd");
	await dialog.locator("input[type=file]").first().setInputFiles(textFile(fileName));
	await isSent;
	await page.keyboard.press("Escape");
	await expect(dialog).toHaveCount(0);
}

test.describe("uploads and details", () => {
	test.use({ storageState: "e2e/.auth/admin.json", viewport: { width: 1440, height: 900 } });

	test("an upload reports its result after its dialog was closed", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Closed ${uniqueSuffix()}`);
		await delayRequests(page, "**/upload-file-cmd", 1_000);
		await uploadAndCloseDialog(page, "report.txt");
		await expect(page.getByRole("link", { name: "report.txt" })).toBeVisible();
		await uploadAndCloseDialog(page, "report.txt");
		await expect(page.getByText("«report.txt» already exists.")).toBeVisible();
	});

	test("a click right after the answer does not add a note twice", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Note ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, textFile("note.txt"));
		await page.getByRole("link", { name: "note.txt" }).first().click();
		const details = await openFileDetails(page);
		await details.getByRole("tab", { name: "Notes" }).click();
		await page.locator('button[data-tooltip="Add note"]').click();
		const dialog = page.getByRole("dialog", { name: "Add note" });
		await dialog.getByRole("textbox", { name: "Title", exact: true }).fill("Once");
		await dialog.getByRole("textbox", { name: "Note", exact: true }).fill("Once only");
		let count = 0;
		await page.route("**/document-note-cmd", async (route) => {
			count++;
			await route.continue();
		});
		// the second click comes as soon as the answer has arrived
		await dialog.getByRole("button", { name: "Add", exact: true }).evaluate((button: HTMLElement) => {
			document.addEventListener("htmx:afterOnLoad", () => button.click(), { once: true });
			button.click();
		});
		await expect(dialog).toHaveCount(0);
		await page.waitForTimeout(500);
		expect(count).toBe(1);
	});

	test("the tabs in the Trash work after a second click on the active one", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Trash ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, textFile("old.txt"));
		page.once("dialog", (dialog) => dialog.accept());
		await chooseInContextMenu(page, "old.txt", "Delete");
		await expect(page.getByRole("link", { name: "old.txt" })).toHaveCount(0);
		await page.getByRole("link", { name: "Trash", exact: true }).first().click();
		await page.getByRole("link", { name: "old.txt" }).first().click();
		const details = await openFileDetails(page);
		const notes = details.getByRole("tab", { name: "Notes" });
		await notes.click();
		await expect(details.getByText("No notes available.")).toBeVisible();
		const refreshed = page.waitForResponse((response) => response.url().includes("/file-tabs-partial"));
		await notes.click();
		expect((await refreshed).ok()).toBeTruthy();
		await details.getByRole("tab", { name: "Tags" }).click();
		await expect(details.getByRole("tab", { name: "Tags", selected: true })).toBeVisible();
	});

	test("the details of an Inbox file stay open after a reload", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Sheet ${uniqueSuffix()}`);
		await page.goto(page.url().replace(/\/browse\/(\?.*)?$/, "/inbox/"));
		await uploadFileWithToolbar(page, textFile("scan.txt"));
		await page.setViewportSize({ width: 1024, height: 768 });
		await page.getByRole("link", { name: "scan.txt" }).first().click();
		await openFileDetails(page);
		await expect(page).toHaveURL(/side_sheet=/);
		await page.reload();
		await expect(page.getByRole("heading", { name: "Details", exact: true })).toBeVisible();
	});

	test("both dates of a range fit into the filters", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Range ${uniqueSuffix()}`, ["Contract"]);
		const filters = await openFiltersTab(page, "Fields");
		await filters.getByText("Start date", { exact: true }).click();
		await filters.getByText("Between", { exact: true }).first().click();
		const end = filters.getByLabel("End", { exact: true });
		await expect(end).toBeVisible();
		const overflow = await end.evaluate((field) => {
			const sheet = field.closest(".js-scrollable-content-body")!;
			const padding = parseFloat(getComputedStyle(sheet).paddingRight);
			return field.getBoundingClientRect().right - sheet.getBoundingClientRect().right + padding;
		});
		expect(overflow).toBeLessThanOrEqual(0);
	});

	test("a folder can be chosen in the Move dialog on a phone in landscape", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Move ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, textFile("moved.txt"));
		await page.getByRole("link", { name: /Create folder/ }).first().click();
		const create = page.getByRole("dialog").filter({ hasText: "Create folder" });
		await create.getByRole("textbox").first().fill("Contracts");
		await create.getByRole("button", { name: "Create", exact: true }).click();
		await expect(create).toHaveCount(0);
		await page.setViewportSize({ width: 844, height: 390 });
		await chooseInContextMenu(page, "moved.txt", "Move");
		const move = page.getByRole("dialog").filter({ hasText: "Current name" });
		await move.getByText("Contracts", { exact: true }).click({ timeout: 3_000 });
		await expect(move.getByRole("heading", { name: "Move file to «Contracts»" })).toBeVisible();
	});

	test("the row of the open file stays marked when another file cannot be opened", async ({ page }) => {
		// wide enough for the list beside the open file and its details
		await page.setViewportSize({ width: 1920, height: 1080 });
		await createSpaceAndSelect(page, `E2E Mark ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, textFile("keep.txt"));
		await uploadFileWithToolbar(page, textFile("gone.txt"));
		const row = (name: string) => page.getByRole("listitem").filter({
			has: page.getByRole("heading", { name, exact: true }),
		}).getByRole("heading", { name, exact: true });
		await row("keep.txt").click();
		await expect(page.locator("#details > header")).toContainText("keep.txt");
		const isMarked = (name: string) => row(name)
			.evaluate((row) => row.closest("label")!.querySelector<HTMLInputElement>("input[type=radio]")!.checked);
		await expect.poll(() => isMarked("keep.txt")).toBe(true);
		await page.context().setOffline(true);
		await row("gone.txt").click();
		await expect(page.locator(".js-snackbar")).toBeVisible();
		await expect.poll(() => isMarked("keep.txt")).toBe(true);
		await page.context().setOffline(false);
		await row("gone.txt").click();
		await expect(page.locator("#details > header")).toContainText("gone.txt");
		expect(await isMarked("gone.txt")).toBe(true);
	});

	test("the title of the tab names the open page", async ({ page }) => {
		await page.goto("/dashboard/");
		await expect(page).toHaveTitle("Dashboard | SimpleDMS");
		await createSpaceAndSelect(page, `E2E Title ${uniqueSuffix()}`);
		await expect(page).toHaveTitle("Files | SimpleDMS");
		await page.getByRole("link", { name: "Trash", exact: true }).first().click();
		await expect(page).toHaveTitle("Trash | SimpleDMS");
		await page.goBack();
		await expect(page).toHaveTitle("Files | SimpleDMS");
	});

	test("Download is one stop for the keyboard", async ({ page }) => {
		await page.setViewportSize({ width: 1000, height: 900 });
		await createSpaceAndSelect(page, `E2E Stop ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, textFile("stop.txt"));
		await page.getByRole("link", { name: "stop.txt" }).first().click();
		const preview = page.locator("#details");
		const download = preview.getByRole("link", { name: "Download", exact: true }).first();
		await expect(download).toBeVisible();
		await preview.getByRole("link", { name: "Close preview" }).focus();
		await page.keyboard.press("Tab");
		await expect(download).toBeFocused();
		await page.keyboard.press("Tab");
		await expect(preview.getByRole("button", { name: "Actions", exact: true }).first()).toBeFocused();
		await page.keyboard.press("Tab");
		const showDetails = preview.getByRole("button", { name: "Show details" });
		await expect(showDetails).toBeFocused();
		await expect(showDetails.locator("i:visible")).toHaveText("dialogs");
		const file = page.waitForEvent("download");
		await download.click();
		expect((await file).suggestedFilename()).toBe("stop.txt");
	});

	test("outlined buttons and chips show the keyboard focus", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Focus ${uniqueSuffix()}`, ["Contract"]);
		const outlineWidth = (element: HTMLElement) => parseFloat(getComputedStyle(element).outlineWidth);
		const filters = await openFiltersTab(page, "Document type");
		const chip = filters.locator("[id^=documentTypeFilter-]").first();
		await expect(chip).toBeVisible();
		await page.keyboard.press("Tab");
		await chip.locator("input").focus();
		expect(await chip.evaluate(outlineWidth)).toBeGreaterThanOrEqual(2);
		await page.goto("/dashboard/account/");
		const button = page.getByRole("link", { name: "Edit account", exact: true }).first();
		await page.keyboard.press("Tab");
		await button.focus();
		expect(await button.evaluate(outlineWidth)).toBeGreaterThanOrEqual(2);
	});

	test("the import from the library is no longer offered after an import", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Import ${uniqueSuffix()}`);
		await page.goto(page.url().replace(/\/browse\/(\?.*)?$/, "/document-types/"));
		const buttons = page.getByRole("link", { name: "Import from library" });
		await buttons.first().click();
		const dialog = page.getByRole("dialog").filter({ hasText: "Import from library" });
		await dialog.getByText("Contract", { exact: true }).click();
		await dialog.getByRole("button", { name: "Import", exact: true }).click();
		await expect(page.getByText("Document types imported.")).toBeVisible();
		await expect(buttons).toHaveCount(0);
	});
});
