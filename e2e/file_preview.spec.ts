import { expect, test } from "@playwright/test";

import { createSpaceAndSelect, uniqueSuffix, uploadFileWithToolbar } from "./helpers";

test.describe("file preview", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	// The test browser has no PDF viewer, like Chrome on Android.
	test("a PDF that cannot be displayed says so", async ({ page }) => {
		await page.setViewportSize({ width: 1440, height: 900 });
		await createSpaceAndSelect(page, `E2E Preview ${uniqueSuffix()}`);
		await uploadFileWithToolbar(page, {
			name: "damaged.pdf",
			mimeType: "application/pdf",
			buffer: Buffer.from("%PDF-1.7\n1 0 obj\n<< /Type /Catalog"),
		});
		await page.getByRole("link", { name: "damaged.pdf" }).click();

		await expect(page.getByText("This PDF cannot be displayed.")).toBeVisible();	});
});
