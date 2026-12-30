import { expect, test, type Page } from "@playwright/test";

import {
	createSpaceAndSelect,
	fixturePath,
	openFileDetails,
	textFile,
	uniqueSuffix,
	uploadFileWithToolbar,
} from "./helpers";
import { createField } from "./mcp_helpers";

// openContract opens a file of the document type "Contract", whose fields are in the returned
// details.
async function openContract(page: Page, fileName: string) {
	await createSpaceAndSelect(page, `E2E Fields ${uniqueSuffix()}`, ["Contract"]);
	await uploadFileWithToolbar(page, textFile(fileName));
	await page.getByRole("link", { name: fileName }).first().click();
	const details = await openFileDetails(page);
	await details.getByText("Contract", { exact: true }).first().click();
	await expect(details.getByLabel("Start date", { exact: true })).toBeVisible();
	// htmx binds the fields only after it settled
	await page.reload();
	return openFileDetails(page);
}

test.describe("self-saving fields", () => {
	test.use({ storageState: "e2e/.auth/admin.json", viewport: { width: 1440, height: 900 } });

	// The save waits for a pause while typing. Leaving the tab removes the field before that.
	test("a date is saved when the tab is left right after typing", async ({ page }) => {
		const details = await openContract(page, "leave.txt");
		const start = details.getByLabel("Start date", { exact: true });
		await start.fill("2026-01-15");
		await details.getByRole("tab", { name: "Info" }).click();
		await expect(start).toHaveCount(0);
		await details.getByRole("tab", { name: "Metadata" }).click();
		await expect(start).toHaveValue("2026-01-15");
	});

	test("a suggested date survives a change right after it", async ({ page }) => {
		const details = await openContract(page, "contract 2026-08-25.txt");
		const start = details.getByLabel("Start date", { exact: true });
		await details.getByRole("button", { name: "2026-08-25" }).first().click();
		await expect(start).toHaveValue("2026-08-25");
		// reloads all fields
		await details.getByLabel("End date", { exact: true }).evaluate(() => {
			document.body.dispatchEvent(new CustomEvent("filePropertyUpdated", { bubbles: true }));
		});
		await expect(page.getByText("«Start date» saved.")).toBeVisible();
		await expect(start).toHaveValue("2026-08-25");
		await page.reload();
		await openFileDetails(page);
		await expect(start).toHaveValue("2026-08-25");
	});

	// The save reloads the fields and the list, which must not replace what is being clicked.
	test("the first click after typing works", async ({ page }) => {
		const details = await openContract(page, "click.txt");
		const name = details.getByLabel("Contract name", { exact: true });
		const start = details.getByLabel("Start date", { exact: true });
		const click = async (label: string) => {
			await details.getByRole("link", { name: label }).hover();
			await page.mouse.down();
			await page.waitForTimeout(300);
			await page.mouse.up();
			await expect(details.getByRole("checkbox", { name: label, exact: true })).toBeChecked();
		};
		await name.fill("Office rent");
		await click("Active");
		await start.fill("2026-01-15");
		await click("Service");
		await page.reload();
		await openFileDetails(page);
		await expect(name).toHaveValue("Office rent");
		await expect(start).toHaveValue("2026-01-15");
	});

	test("a click works while the pause after typing ends", async ({ page }) => {
		const details = await openContract(page, "pause.txt");
		await details.getByLabel("Contract name", { exact: true }).fill("Office rent");
		await details.getByRole("link", { name: "Active" }).hover();
		await page.waitForTimeout(800);
		await page.mouse.down();
		await page.waitForTimeout(500); // the pause of one second ends here
		await page.mouse.up();
		await expect(details.getByRole("checkbox", { name: "Active", exact: true })).toBeChecked();
		await expect(page.getByText("«Active» assigned.")).toBeVisible();
	});

	test("another tab shows the value that was just typed", async ({ page }) => {
		const details = await openContract(page, "tabs.txt");
		const name = details.getByLabel("Contract name", { exact: true });
		await name.fill("First");
		await expect(page.getByText("«Contract name» saved.")).toBeVisible();
		// The server answers before it has saved the value, and the answer arrives afterwards.
		await page.route("**/set-file-property-cmd", async (route) => {
			await new Promise((resolve) => setTimeout(resolve, 200));
			await route.continue();
		});
		await page.route("**/file-tabs-partial", async (route) => {
			const response = await route.fetch();
			await new Promise((resolve) => setTimeout(resolve, 600));
			await route.fulfill({ response });
		});
		await name.fill("Second");
		await details.getByRole("tab", { name: "Fields" }).click();
		await expect(details.getByRole("tab", { name: "Fields", selected: true })).toBeVisible();
		await expect(name).toHaveValue("Second");
	});

	test("a second change is saved although the first one is still being saved", async ({ page }) => {
		const details = await openContract(page, "slow.txt");
		const name = details.getByLabel("Contract name", { exact: true });
		await page.route("**/set-file-property-cmd", async (route) => {
			await new Promise((resolve) => setTimeout(resolve, 1_000));
			await route.continue();
		});
		await name.fill("Frist");
		await name.blur();
		await name.fill("First");
		await details.getByRole("tab", { name: "Info" }).click();
		await expect(name).toHaveCount(0);
		await details.getByRole("tab", { name: "Metadata" }).click();
		await expect(name).toHaveValue("First");
	});

	for (const leave of ["reload", "goBack"] as const) {
		test(`a value typed right before ${leave} is saved`, async ({ page }) => {
			const details = await openContract(page, "unload.txt");
			const fileURL = page.url();
			const name = details.getByLabel("Contract name", { exact: true });
			await name.fill("Office rent");
			await page[leave]();
			// the page can be loaded before the value is stored
			await expect(async () => {
				await page.goto(fileURL);
				await openFileDetails(page);
				await expect(name).toHaveValue("Office rent", { timeout: 1_000 });
			}).toPass({ timeout: 15_000 });
		});
	}

	test("a field shows what is saved after it was left", async ({ page }) => {
		await openContract(page, "shown.txt");
		const fileURL = page.url();
		await createField(page, fileURL.replace(/\/browse\/.*/, "/inbox/"), "Amount", "Money");
		await page.goto(fileURL);
		const details = await openFileDetails(page);
		await details.getByRole("tab", { name: "Fields" }).click();
		await details.getByRole("link", { name: "Add field" }).click();
		await page.getByRole("dialog", { name: "Add field" }).getByText("Amount").click();
		const add = page.getByRole("dialog").filter({ has: page.getByRole("button", { name: "Add", exact: true }) });
		await add.getByRole("textbox", { name: /^Amount/ }).fill("5");
		await add.getByRole("button", { name: "Add", exact: true }).click();
		await expect(add).toHaveCount(0);
		await page.getByRole("dialog", { name: "Add field" }).getByRole("button", { name: "Close" }).last().click();

		const amount = details.getByRole("textbox", { name: /^Amount/ });
		await expect(amount).toHaveValue("5.00");
		await amount.fill("1.234,5");
		await expect(page.getByText("«Amount» saved.")).toBeVisible();
		await amount.blur();
		await expect(amount).toHaveValue("1234.50");
	});

	test("a date that cannot be saved does not stay", async ({ page }) => {
		const details = await openContract(page, "date.txt");
		const start = details.getByLabel("Start date", { exact: true });
		await start.fill("2026-01-15");
		await expect(page.getByText("«Start date» saved.")).toBeVisible();
		await start.press("Backspace"); // removes the month only
		await expect(start).toHaveValue("");
		await start.blur();
		await expect(start).toHaveValue("2026-01-15");
	});

	test("a chip shows what is saved after a double click", async ({ page }) => {
		const details = await openContract(page, "chip.txt");
		await page.route("**/tagging/*", async (route) => {
			await new Promise((resolve) => setTimeout(resolve, 100));
			await route.continue();
		});
		const chip = details.getByRole("checkbox", { name: "Service", exact: true });
		await details.getByRole("link", { name: "Service" }).hover();
		for (const clickCount of [1, 2]) {
			await page.mouse.down({ clickCount });
			await page.mouse.up({ clickCount });
			await page.waitForTimeout(150);
		}
		await page.waitForTimeout(1_500);
		const isShown = await chip.isChecked();
		await page.reload();
		await openFileDetails(page);
		await expect(chip).toBeChecked({ checked: isShown });
	});

	// An emptied field is removed from the file, together with its input in the tab "Fields".
	test("an emptied field stays until it is left", async ({ page }) => {
		const details = await openContract(page, "emptied.txt");
		const start = details.getByLabel("Start date", { exact: true });
		await start.fill("2026-01-15");
		await expect(page.getByText("«Start date» saved.")).toBeVisible();
		await details.getByRole("tab", { name: "Fields" }).click();
		await start.focus();
		await start.fill("");
		await page.waitForTimeout(1_500);
		await expect(start).toBeFocused();
		await start.fill("2027-02-16");
		await start.blur();
		await expect(page.getByText("«Start date» saved.")).toBeVisible();
		await page.reload();
		await openFileDetails(page);
		await expect(start).toHaveValue("2027-02-16");
	});

	test("the title of the open file follows its document type", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Title ${uniqueSuffix()}`, ["Contract"]);
		await uploadFileWithToolbar(page, textFile("title.txt"));
		await page.getByRole("link", { name: "title.txt" }).first().click();
		const details = await openFileDetails(page);
		await details.getByText("Contract", { exact: true }).first().click();
		await expect(page.locator("#details > header")).toContainText("Contract: title.txt");
	});

	// Saving a field reloads all fields. The reload after the first date must not reset the
	// second one, which is only sent after a delay.
	test("dates entered in quick succession are both saved", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Dates ${uniqueSuffix()}`, ["Contract"]);
		await uploadFileWithToolbar(page, fixturePath("upload-alpha.txt"));
		await page.getByRole("link", { name: "upload-alpha.txt" }).first().click();
		const details = await openFileDetails(page);
		const start = details.getByLabel("Start date", { exact: true });
		const end = details.getByLabel("End date", { exact: true });
		await details.getByText("Contract", { exact: true }).first().click();
		await expect(start).toBeVisible();
		// htmx binds the fields only after it settled
		await page.reload();
		await openFileDetails(page);

		const saved: (string | null)[] = [];
		page.on("response", (response) => {
			if (!response.url().includes("/set-file-property-cmd")) return;
			saved.push(new URLSearchParams(response.request().postData() ?? "").get("DateValue"));
		});
		await start.fill("2026-01-15");
		await page.waitForTimeout(700);
		await end.fill("2027-01-14");
		await expect.poll(() => saved).toEqual(["2026-01-15", "2027-01-14"]);

		await page.reload();
		await openFileDetails(page);
		await expect(start).toHaveValue("2026-01-15");
		await expect(end).toHaveValue("2027-01-14");
	});

	test("Escape closes the sort menu and returns focus to its button", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Escape ${uniqueSuffix()}`);
		const button = page.getByRole("button", { name: /sort/i }).first();
		await button.click();
		const menu = page.locator("menu:popover-open");
		await expect(menu).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(menu).toHaveCount(0);
		await expect(button).toBeFocused();
	});
});
