import { expect, type Page, test } from "@playwright/test";

import { createSpaceAndSelect, textFile, uniqueSuffix, uploadFileWithToolbar } from "./helpers";

test.use({ channel: "chromium", storageState: "e2e/.auth/admin.json", isMobile: true, hasTouch: true });

test("a mobile document preview fills the screen below the toolbar", async ({ page }) => {
	await page.setViewportSize({ width: 1000, height: 844 });
	await createSpaceAndSelect(page, `E2E Mobile ${uniqueSuffix()}`);
	const name = "Long document.txt";
	await uploadFileWithToolbar(page, textFile(name, "Test document\n".repeat(200)));

	await page.setViewportSize({ width: 390, height: 844 });
	await page.getByRole("link", { name }).first().click();
	const document = page.locator("#details object");
	await expect(document).toBeVisible();
	await expect.poll(async () => (await document.boundingBox())!.height).toBeGreaterThan(740);
});

async function uploadPDF(page: Page) {
	const source = await page.context().newPage();
	await source.setContent(`<style>@page { size: 400px 600px; margin: 0 } body { margin: 0 }
		section { background: lightblue; height: 600px; font-size: 32px }</style>
		<section>First page</section><section>Second page</section><section>Third page</section>`);
	const buffer = await source.pdf({ preferCSSPageSize: true, printBackground: true });
	await source.close();
	await page.setViewportSize({ width: 1000, height: 844 });
	await createSpaceAndSelect(page, `E2E PDF ${uniqueSuffix()}`);
	await uploadFileWithToolbar(page, { name: "Three pages.pdf", mimeType: "application/pdf", buffer });
}

test("mobile PDF pages fill the viewport width and keep their proportions", async ({ page }) => {
	await uploadPDF(page);

	await page.setViewportSize({ width: 390, height: 844 });
	await page.getByRole("link", { name: "Three pages.pdf" }).first().click();
	const pages = page.locator("#details canvas");
	await expect(pages).toHaveCount(3);
	await expect.poll(() => pages.first().evaluate((canvas: HTMLCanvasElement) =>
		canvas.getContext("2d")!.getImageData(100, 100, 1, 1).data[3],
	)).toBe(255);
	for (const width of [390, 360]) {
		await page.setViewportSize({ width, height: 844 });
		await expect(pages.first()).toHaveCSS("width", `${width}px`);
		await expect(pages.first()).toHaveCSS("height", `${width * 1.5}px`);
		await expect(pages.last()).toHaveCSS("width", `${width}px`);
	}
	await page.setViewportSize({ width: 1000, height: 844 });
	await expect(page.locator("#details object")).toBeHidden();
	await expect(pages.first()).toBeVisible();
	await page.setViewportSize({ width: 390, height: 844 });
	await expect(pages.first()).toBeVisible();
	await expect(pages.first()).toHaveCSS("width", "390px");
});

test.describe("desktop PDF preview", () => {
	test.use({ isMobile: false, hasTouch: false });

	test("device emulation fits the PDF to the preview even at desktop width", async ({ page }) => {
		await uploadPDF(page);
		await page.getByRole("link", { name: "Three pages.pdf" }).first().click();
		const viewer = page.locator("#details object");
		const canvas = page.locator("#details canvas").first();
		await expect(viewer).toBeVisible();
		await expect(canvas).toBeAttached();
		const session = await page.context().newCDPSession(page);
		const previewWidth = (await viewer.boundingBox())!.width;
		await session.send("Emulation.setDeviceMetricsOverride", {
			width: 1000, height: 844, deviceScaleFactor: 2, mobile: true, scale: 0.85,
		});
		await session.send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 1 });
		await expect(canvas).toBeVisible();
		await expect(viewer).toBeHidden();
		await expect.poll(async () => (await canvas.boundingBox())?.width).toBe(previewWidth);
		await expect.poll(() => canvas.evaluate((element: HTMLCanvasElement) =>
			element.getContext("2d")!.getImageData(100, 100, 1, 1).data[3],
		)).toBe(255);
		for (const width of [390, 1440]) {
			await session.send("Emulation.setDeviceMetricsOverride", {
				width, height: 844, deviceScaleFactor: 2, mobile: true,
			});
			await expect(canvas).toBeVisible();
			await expect.poll(() => canvas.evaluate(element =>
				element.clientWidth === element.parentElement!.clientWidth,
			)).toBe(true);
		}
		await session.send("Emulation.setTouchEmulationEnabled", { enabled: false });
		await session.send("Emulation.clearDeviceMetricsOverride");
		await expect(viewer).toBeVisible();
		await expect(canvas).toBeHidden();
	});
});
