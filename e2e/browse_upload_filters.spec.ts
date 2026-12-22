import { expect, test } from "@playwright/test";

import {
	createSpaceAndSelect,
	fixturePath,
	isLargeScreen,
	openFileDetails,
	openFiltersTab,
	uniqueSuffix,
	uploadFileWithToolbar,
} from "./helpers";

test.describe("browse, upload, and filters", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	test("creates and opens a directory from browse", async ({ page }) => {
		const spaceName = `E2E Browse ${uniqueSuffix()}`;
		const dirName = `dir-${uniqueSuffix()}`;

		await createSpaceAndSelect(page, spaceName, ["Invoice", "Receipt"]);
		await page.getByRole("link", { name: "create_new_folder Create folder", exact: true }).first().click();
		await page.getByRole("textbox", { name: "Folder name" }).fill(dirName);
		await page.getByRole("button", { name: "Create", exact: true }).click();

		await expect(page.getByRole("heading", { name: dirName })).toBeVisible();
		await page.getByRole("link", { name: new RegExp(`folder ${dirName}`) }).click();
		await expect(page).toHaveURL(/\/browse\/[^/]+$/);
		await expect(page.getByRole("heading", { name: "No files or folders available yet." })).toBeVisible();
	});

	test("uploads a file and supports filename search", async ({ page }) => {
		const spaceName = `E2E Upload ${uniqueSuffix()}`;
		const fileName = `upload-alpha.txt`;

		await createSpaceAndSelect(page, spaceName, ["Invoice", "Receipt"]);
		await uploadFileWithToolbar(page, fixturePath(fileName));

		await expect(page.getByRole("heading", { name: fileName })).toBeVisible();
		const search = page.getByRole("searchbox", { name: "Search" });
		await search.fill(fileName);
		await expect(page.getByRole("heading", { name: fileName })).toBeVisible();

		await search.fill("no-match-search-token");
		await expect(page.getByRole("heading", { name: "No matching files or folders." })).toBeVisible();
	});

	test("highlights the inbox filter button while a source filter is active", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E InboxFilter ${uniqueSuffix()}`);
		await page.goto(page.url().replace(/\/browse\/(\?.*)?$/, "/inbox/"));

		const filterButtonIcon = page.getByRole("button", { name: "Filter by source" }).locator("i");
		await expect(filterButtonIcon).not.toHaveClass(/\bfill\b/);

		const sourceFilter = page.locator("#filterSourceDialog");
		if (!isLargeScreen(page)) {
			await page.getByRole("button", { name: "Filter by source" }).click();
		}
		await sourceFilter.getByText("Web upload", { exact: true }).click();
		await expect(page).toHaveURL(/source=/);
		await expect(filterButtonIcon).toHaveClass(/\bfill\b/);
		await expect(page.getByRole("heading", { name: "No matching files." })).toBeAttached();

		await sourceFilter.getByText("Web upload", { exact: true }).click();
		await expect(page).not.toHaveURL(/source=/);
		await expect(filterButtonIcon).not.toHaveClass(/\bfill\b/);
		await expect(page.getByRole("heading", { name: "No files available yet." })).toBeAttached();
	});

	test("keeps the active filter tab in view and fades out hidden tabs", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E FilterTabs ${uniqueSuffix()}`);
		const filters = await openFiltersTab(page, "Document type");
		const row = filters.locator(".js-tab-row");
		const hiddenWidth = (end: "start" | "end") => row.evaluate((element, side) =>
			parseFloat(getComputedStyle(element).getPropertyValue(`--tabs-hidden-${side}`)), end);
		// Narrow enough that the tabs do not fit, whatever the font.
		await page.addStyleTag({ content: ".js-tab-row { max-width: 240px; }" });
		await expect.poll(() => hiddenWidth("end")).toBeGreaterThan(0);
		expect(await hiddenWidth("start")).toBe(0);
		// The scrollbar would add to the row's height.
		expect(await row.evaluate((element) => element.offsetHeight - element.clientHeight)).toBe(0);

		await filters.getByRole("tab", { name: "File types" }).click();
		const activeTab = filters.getByRole("tab", { name: "File types", selected: true });
		await expect(activeTab).toBeInViewport({ ratio: 0.98 });
		await expect.poll(() => hiddenWidth("end")).toBeLessThan(1);
		expect(await hiddenWidth("start")).toBeGreaterThan(0);

		// Pulling the row with the mouse scrolls it without switching to the tab under the pointer.
		const box = (await row.boundingBox())!;
		const y = box.y + box.height / 2;
		await page.mouse.move(box.x + 60, y);
		await page.mouse.down();
		await page.mouse.move(box.x + 120, y, { steps: 5 });
		await page.mouse.move(box.x + 600, y, { steps: 5 });
		await expect.poll(() => hiddenWidth("start")).toBe(0);
		await page.mouse.move(box.x + 60, y);
		await page.mouse.up();
		await expect(activeTab).toBeVisible();

		// A plain click still switches.
		await filters.getByRole("tab", { name: "Fields" }).click();
		await expect(filters.getByRole("tab", { name: "Fields", selected: true })).toBeVisible();
	});

	test("filters files by selected document type", async ({ page }) => {
		const spaceName = `E2E DocFilter ${uniqueSuffix()}`;
		const fileName = `upload-beta.txt`;

		await createSpaceAndSelect(page, spaceName, ["Invoice", "Receipt"]);
		await uploadFileWithToolbar(page, fixturePath(fileName));
		await page.getByRole("link", { name: new RegExp(`description ${fileName}`) }).click();
		const details = await openFileDetails(page);
		await details.getByRole("link", { name: "Invoice" }).click();
		await expect(page.getByText("Document type selected.")).toBeVisible();
		await page.getByRole("button", { name: "close" }).click();
		await page.getByRole("link", { name: "close", exact: true }).click();

		const filtersButtonIcon = page.locator("#filtersBtn i");
		await expect(filtersButtonIcon).not.toHaveClass(/\bfill\b/);

		const filters = await openFiltersTab(page, "Document type");
		const resetButton = filters.getByRole("button", { name: "Reset filters" });
		await expect(resetButton).toBeHidden();
		await filters.getByRole("link", { name: "Receipt" }).click();
		await expect(page).toHaveURL(/document_type_id=/);
		await expect(page.getByRole("heading", { name: "No matching files or folders." })).toBeVisible();
		await expect(filtersButtonIcon).toHaveClass(/\bfill\b/);
		const documentTypeBadge = filters.locator("#filterTabBadge-document-type");
		await expect(documentTypeBadge).toBeVisible();

		await filters.getByRole("link", { name: /Receipt close/ }).click();
		await filters.getByRole("link", { name: "Invoice" }).click();
		await expect(page.getByRole("heading", { name: fileName })).toBeVisible();

		await resetButton.click();
		await expect(page.getByText("Filters reset.")).toBeVisible();
		await expect(resetButton).toBeHidden();
		await expect(page).not.toHaveURL(/document_type_id=/);
		await expect(filtersButtonIcon).not.toHaveClass(/\bfill\b/);
		await expect(documentTypeBadge).toBeHidden();
		await expect(filters.getByRole("link", { name: "Receipt" })).toBeVisible();
		await expect(page.getByRole("heading", { name: fileName })).toBeVisible();
	});
});
