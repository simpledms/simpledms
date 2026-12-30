import { expect, test, type Locator, type Page } from "@playwright/test";

import {
	createSpaceAndSelect,
	expandMenu,
	fixturePath,
	goToSpaces,
	rememberSpaceToCreate,
	textFile,
	uniqueSuffix,
	uploadFileWithToolbar,
} from "./helpers";

async function expandNavigation(page: Page) {
	const toggle = page.getByRole("button", { name: "Main menu", exact: true }).first();
	await expandMenu(toggle);
}

// showTooltip enters a control with the pointer. A snackbar can cover the control at the end of the
// page; Playwright then scrolls while it hovers, which hides the tooltip as designed. Enter again.
async function showTooltip(page: Page, trigger: Locator) {
	await expect(async () => {
		await trigger.scrollIntoViewIfNeeded();
		await page.mouse.move(0, 0);
		await trigger.hover();
		await expect(page.getByRole("tooltip")).toBeVisible({ timeout: 1_000 });
	}).toPass({ timeout: 10_000 });
}

async function createSpace(page: Page) {
	await goToSpaces(page);
	await page.getByRole("link", { name: /Create Space/ }).first().click();
	const name = `E2E Overflow ${uniqueSuffix()}`;
	await page.getByRole("textbox", { name: "Name", exact: true }).fill(name);
	await page.getByRole("checkbox", { name: "Add me as space owner" }).check();
	rememberSpaceToCreate(page, name);
	await page.getByRole("button", { name: "Create", exact: true }).click();
	await expect(page.getByRole("dialog")).toHaveCount(0);
	const heading = page.getByRole("heading", { name, exact: true });
	return page.locator("[hx-get]").filter({ has: heading }).last();
}

async function checkMenu(page: Page, owner: Locator, touch: boolean) {
	const trigger = owner.getByRole("button", { name: "Actions", exact: true }).first();
	const menu = owner.getByRole("menu").first();
	const url = page.url();
	const checked = await page.locator("input[type=radio]:checked").evaluateAll(
		inputs => inputs.map(input => input.id),
	);
	if (touch) await trigger.tap();
	else await trigger.click();
	await expect(menu).toBeVisible();
	await expect(trigger).toHaveAttribute("aria-expanded", "true");
	await expect(page).toHaveURL(url);
	expect(await page.locator("input[type=radio]:checked").evaluateAll(
		inputs => inputs.map(input => input.id),
	)).toEqual(checked);
	const rect = await menu.boundingBox();
	expect(rect!.x).toBeGreaterThanOrEqual(0);
	expect(rect!.x + rect!.width).toBeLessThanOrEqual(page.viewportSize()!.width);
	await page.keyboard.press("Escape");
	await expect(menu).not.toBeVisible();
	await expect(trigger).toBeFocused();
	await page.keyboard.press("Enter");
	await expect(menu).toBeVisible();
	await page.keyboard.press("Escape");
	await owner.getByRole("heading").first().click({ button: "right" });
	await expect(menu).toBeVisible();
	await page.keyboard.press("Escape");
	await expect(trigger).toHaveAttribute("aria-expanded", "false");
}

test.describe("menu at the bottom of the window", () => {
	test.use({ storageState: "e2e/.auth/admin.json", viewport: { width: 1440, height: 900 } });

	test("is fully visible", async ({ page }) => {
		await createSpaceAndSelect(page, `E2E Bottom ${uniqueSuffix()}`);
		await uploadFileWithToolbar(
			page, Array.from({ length: 16 }, (_, index) => textFile(`file-${index + 10}.txt`)),
		);
		const height = page.viewportSize()!.height;
		const triggers = page.locator("#fileList, #innerContent").first()
			.getByRole("button", { name: "Actions", exact: true });
		await expect(triggers).toHaveCount(16);
		const boxes = await triggers.evaluateAll(
			(buttons) => buttons.map((button) => button.getBoundingClientRect().bottom),
		);
		const last = boxes.findLastIndex((bottom) => bottom < height);
		await triggers.nth(last).click();
		const menu = page.getByRole("menu").filter({ visible: true }).first();
		await expect(menu.getByText("Delete", { exact: true })).toBeVisible();
		const rect = (await menu.boundingBox())!;
		expect(rect.y + rect.height).toBeLessThanOrEqual(height);
	});
});

for (const touch of [false, true]) {
	test.describe(touch ? "mobile overflow" : "desktop overflow", () => {
		test.use({
			storageState: "e2e/.auth/admin.json",
			viewport: touch ? { width: 390, height: 844 } : { width: 1440, height: 1000 },
			isMobile: touch,
			hasTouch: touch,
		});

		test("cards, nested lists and radio rows retain their primary actions", async ({ page }) => {
			const errors: string[] = [];
			page.on("pageerror", error => errors.push(error.message));
			const card = await createSpace(page);
			await checkMenu(page, card, touch);
			await card.getByRole("button", { name: "Actions", exact: true }).click();
			await card.getByRole("link", { name: "Tags", exact: true }).click();

			await page.getByRole("link", { name: /Create tag or group/ }).first().click();
			await page.getByRole("textbox", { name: "Name", exact: true }).fill("Parent group");
			await page.getByRole("combobox", { name: "Type", exact: true }).selectOption({ label: "Group" });
			await page.getByRole("button", { name: "Create", exact: true }).click();
			const group = page.getByRole("listitem").filter({
				has: page.getByRole("heading", { name: "Parent group", exact: true }),
			});
			await checkMenu(page, group, touch);
			await expect(group.locator("details")).not.toHaveAttribute("open");
			await group.getByRole("heading", { name: "Parent group", exact: true }).click();
			await group.getByRole("heading", { name: "Create tag", exact: true }).click();
			await page.getByRole("textbox", { name: "Name", exact: true }).fill("Child tag");
			await page.getByRole("combobox", { name: "Type", exact: true }).selectOption({ label: "Simple" });
			await page.getByRole("button", { name: "Create", exact: true }).click();
			const child = group.getByRole("listitem").filter({
				has: page.getByRole("heading", { name: "Child tag", exact: true }),
			});
			await checkMenu(page, child, touch);
			await expect(group.locator("details").first()).toHaveAttribute("open");
			await child.getByRole("button", { name: "Actions", exact: true }).click();
			await child.getByRole("link", { name: "Edit", exact: true }).click();
			await page.getByRole("textbox", { name: "Name", exact: true }).fill("Renamed child");
			await page.getByRole("button", { name: "Save", exact: true }).click();
			await expect(group.getByRole("heading", { name: "Renamed child", exact: true })).toBeVisible();

			await expandNavigation(page);
			await page.getByRole("link", { name: "Files", exact: true }).click();
			if (!touch) await expandNavigation(page);
			await page.getByRole("link", { name: /Upload file/ }).first().click();
			const upload = page.getByRole("dialog").filter({ hasText: "File upload" });
			await upload.locator("input[type=file]").first().setInputFiles([
				fixturePath("upload-alpha.txt"), fixturePath("upload-beta.txt"),
			]);
			await expect(upload.getByText("Upload complete")).toBeVisible();
			await upload.getByRole("button", { name: "Close dialog", exact: true }).click();
			const file = page.getByRole("listitem").filter({
				has: page.getByRole("heading", { name: "upload-alpha.txt", exact: true }),
			});
			await checkMenu(page, file, touch);
			const unselectedColor = await file.getByRole("button", { name: "Actions", exact: true })
				.locator("i").evaluate(element => getComputedStyle(element).color);
			// Exercise native radio selection before navigation replaces the list on mobile.
			await file.locator('input[type=radio]').evaluate((input: HTMLInputElement) => input.click());
			await expect(file.locator('input[type=radio]')).toBeChecked();
			const selectedColor = await file.getByRole("heading").evaluate(
				element => getComputedStyle(element).color,
			);
			const actions = file.getByRole("button", { name: "Actions", exact: true });
			await expect(actions.locator("i")).toHaveCSS("color", selectedColor);
			await actions.focus();
			await expect(actions.locator("i")).toHaveCSS("color", selectedColor);
			if (!touch) {
				await actions.hover();
				await expect(actions.locator("div").first()).toHaveCSS(
					"background-color", selectedColor.replace("rgb(", "rgba(").replace(")", ", 0.08)"),
				);
			}
			const otherFile = page.getByRole("listitem").filter({
				has: page.getByRole("heading", { name: "upload-beta.txt", exact: true }),
			});
			await otherFile.locator('input[type=radio]')
				.evaluate((input: HTMLInputElement) => input.click());
			await expect(otherFile.locator('input[type=radio]')).toBeChecked();
			await expect(file.getByRole("button", { name: "Actions", exact: true }).locator("i"))
				.toHaveCSS("color", unselectedColor);
			await file.getByRole("heading", { name: "upload-alpha.txt", exact: true }).click();
			await expect(page).toHaveURL(/\/browse\/[^/]+\//);
			expect(errors).toEqual([]);
		});
	});
}

test.describe("plain tooltips", () => {
	test.use({ storageState: "e2e/.auth/admin.json" });

	// The browser reports the pointer leaving a hidden tooltip late, for example when the window
	// gets focus back after Tab moved focus out of the page and Shift+Tab returned it. That must
	// not cancel the tooltip of the control that just got keyboard focus.
	test("keyboard focus keeps its tooltip when a hidden tooltip reports the pointer leaving", async ({ page }) => {
		const card = await createSpace(page);
		const trigger = card.getByRole("button", { name: "Actions", exact: true });
		await showTooltip(page, trigger);
		const tooltip = page.getByRole("tooltip");
		await page.keyboard.press("Escape");
		await expect(tooltip).not.toBeVisible();

		// the events of Shift+Tab back into the page, as Chrome dispatches them
		await trigger.evaluate(element => {
			document.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", shiftKey: true, bubbles: true }));
			(element as HTMLElement).focus();
			document.getElementById("app-tooltip")!.dispatchEvent(new PointerEvent("pointerout", {
				bubbles: true,
				pointerType: "mouse",
				relatedTarget: document.body,
			}));
		});
		await expect(trigger).toBeFocused();
		await expect(tooltip).toBeVisible();
		await expect(tooltip).toHaveText("Actions");
		// still shown after the delay of a hide the late event might have scheduled
		await page.waitForTimeout(300);
		await expect(tooltip).toBeVisible();
	});

	// Focusing a control scrolls it into view when needed. The scroll that follows must not hide the
	// keyboard tooltip of that control; the tooltip moves along with it.
	test("keyboard focus that scrolls its control into view keeps its tooltip", async ({ page }) => {
		const card = await createSpace(page);
		const trigger = card.getByRole("button", { name: "Actions", exact: true });
		await page.setViewportSize({ width: 1440, height: 220 });
		await page.mouse.move(0, 0);
		// scroll the card out of view, above the visible part of the page
		await card.evaluate(element => {
			(element as HTMLElement).style.marginBottom = "100vh";
			for (const element of document.querySelectorAll("*")) element.scrollTop = element.scrollHeight;
		});
		await expect(trigger).not.toBeInViewport();

		await trigger.evaluate(element => {
			document.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", bubbles: true }));
			(element as HTMLElement).focus();
		});
		await expect(trigger).toBeInViewport();
		const tooltip = page.getByRole("tooltip");
		await expect(tooltip).toBeVisible();
		await expect(tooltip).toHaveText("Actions");
		// still shown after the scroll events of the focus
		await page.waitForTimeout(300);
		await expect(tooltip).toBeVisible();
		const tip = (await tooltip.boundingBox())!;
		const control = (await trigger.boundingBox())!;
		expect(Math.abs(tip.y + tip.height / 2 - (control.y + control.height / 2))).toBeLessThan(80);
	});

	test("hover, keyboard, Escape, modal and HTMX lifecycle", async ({ page }) => {
		const card = await createSpace(page);
		const trigger = card.getByRole("button", { name: "Actions", exact: true });
		await showTooltip(page, trigger);
		const tooltip = page.getByRole("tooltip");
		await expect(tooltip).toHaveText("Actions");
		await expect(tooltip).toBeVisible();
		await expect(trigger).not.toHaveAttribute("title");
		await expect(trigger).toHaveAttribute("aria-describedby", "app-tooltip");
		await tooltip.hover();
		await expect(tooltip).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(tooltip).not.toBeVisible();
		await expect(trigger).not.toHaveAttribute("aria-describedby");
		await trigger.focus();
		await page.keyboard.press("Tab");
		await page.keyboard.press("Shift+Tab");
		await expect(trigger).toBeFocused();
		await expect(tooltip).toBeVisible();
		await trigger.click();
		await expect(tooltip).not.toBeVisible();
		await page.getByRole("menu").filter({ visible: true })
			.getByRole("link", { name: "Edit", exact: true }).click();
		const dialog = page.getByRole("dialog");
		await expect(dialog).toBeVisible();
		// Exercise unusual text and pre-existing descriptions on a real dialog control.
		const input = dialog.getByRole("textbox", { name: "Name", exact: true });
		await input.evaluate(element => {
			element.setAttribute("data-tooltip", "Created: Today\nAuthor: <b>Not markup</b>");
			element.setAttribute("aria-describedby", "existing-help");
		});
		// The dialog can open under the pointer; enter the field from outside, as for the trigger.
		await page.mouse.move(0, 0);
		await input.hover();
		await expect(tooltip).toHaveText("Created: Today\nAuthor: <b>Not markup</b>");
		await expect(tooltip.locator("b")).toHaveCount(0);
		await expect(input).toHaveAttribute("aria-describedby", "existing-help app-tooltip");
		await expect(dialog.locator("#app-tooltip")).toBeVisible();
		await page.keyboard.press("Escape");
		await expect(dialog).toBeVisible();
		await expect(input).toHaveAttribute("aria-describedby", "existing-help");
		await dialog.getByRole("button", { name: "Save", exact: true }).click();
		await expect(dialog).not.toBeVisible();
		await showTooltip(page, trigger);
		await page.setViewportSize({ width: 390, height: 844 });
		await expect(tooltip).not.toBeVisible();
		await showTooltip(page, trigger);
		const rect = await tooltip.boundingBox();
		expect(rect!.x).toBeGreaterThanOrEqual(8);
		expect(rect!.x + rect!.width).toBeLessThanOrEqual(382);
	});
});
