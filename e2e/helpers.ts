import { expect, type Locator, type Page, type Response } from "@playwright/test";
import { appendFileSync, mkdirSync } from "node:fs";
import path from "node:path";

export const loginEmail = process.env.E2E_LOGIN_EMAIL ?? "dev+admin@simpledms.app";
export const loginPassword = process.env.E2E_LOGIN_PASSWORD ?? "123456789012";

export function uniqueSuffix() {
	return `${Date.now()}-${Math.floor(Math.random() * 10_000)}`;
}

// The server accepts one password sign-in per account every 10 seconds.
const accountSignInIntervalMs = 10_000;

export function isSignInResponse(response: Response) {
	return response.request().method() === "POST"
		&& new URL(response.url()).pathname === "/-/auth/sign-in-cmd";
}

export function signIn(page: Page) {
	return signInAttempt(page, 0);
}

async function signInAttempt(page: Page, attempt: number): Promise<void> {
	if (attempt === 3) {
		throw new Error("Sign-in stayed rate-limited");
	}

	await page.goto("/");
	await page.getByRole("textbox", { name: "Email" }).fill(loginEmail);
	await page.getByRole("textbox", { name: "Password" }).fill(loginPassword);
	const responsePromise = page.waitForResponse(isSignInResponse);
	await page.getByRole("button", { name: "Sign in", exact: true }).click();
	const response = await responsePromise;

	if (response.headers()["hx-redirect"]) {
		// the dashboard leads to the organization's page once there is one
		await expect(page).toHaveURL(/\/(dashboard|org\/[^/]+\/spaces)\/$/);
		return;
	}

	const body = await response.text();
	if (response.status() !== 401 || !body.includes("Too many sign-in attempts")) {
		throw new Error(
			`Sign-in failed with status ${response.status()}; check E2E_LOGIN_EMAIL and E2E_LOGIN_PASSWORD`,
		);
	}
	// Another sign-in for the same account happened recently, for example in global setup.
	await page.waitForTimeout(accountSignInIntervalMs);
	return signInAttempt(page, attempt + 1);
}

// confirmIdentity types the password that sensitive commands ask for in their dialog.
export async function confirmIdentity(dialog: Locator, password = loginPassword) {
	await dialog.locator('input[type=password][name="IdentityConfirmation"]').fill(password);
}

export async function goToSpaces(page: Page) {
	// The dashboard is the organization's page, which lists its Spaces.
	await page.goto("/dashboard/");
	await expect(page).toHaveURL(/\/org\/[^/]+\/spaces\/$/);
}

// selectNavigationSection switches the expanded rail to a section, such as Account or an
// organization, through its selector; the rail must be expanded.
export async function selectNavigationSection(page: Page, section: string) {
	await page.getByRole("button", { name: "Switch section", exact: true }).first().click();
	await page.getByRole("menu").getByText(section, { exact: true }).first().click();
}

export async function goToUsers(page: Page) {
	// Users is a destination of the organization section of the navigation rail.
	await goToSpaces(page);
	await page.getByRole("link", { name: "Users", exact: true }).click();
	await expect(page).toHaveURL(/\/org\/[^/]+\/manage-users\/$/);
}

export async function openCreateSpaceDialog(page: Page) {
	const emptyStateCreate = page.getByRole("button", { name: "Create Space" });
	if (await emptyStateCreate.count()) {
		await emptyStateCreate.first().click();
	} else {
		await page.getByRole("link", { name: /Create Space/ }).first().click();
	}
	await expect(page.getByRole("heading", { name: "Create Space" })).toBeVisible();
}

// Spaces created by the tests are recorded here and deleted by global.teardown.ts, so repeated
// runs don't fill the account; a long list of Spaces slows down every page that shows them.
export const createdSpacesPath = path.join(process.cwd(), "e2e/.auth/created-spaces.jsonl");

// rememberSpaceToCreate records the Space a test is about to create in the organization of the
// current page. Call it before submitting the form, so the Space is deleted even if the test
// fails before it sees the Space; names must be unique, see uniqueSuffix.
export function rememberSpaceToCreate(page: Page, name: string) {
	const tenantID = page.url().match(/\/org\/([^/]+)\//)?.[1];
	if (!tenantID) {
		throw new Error(`Not a page of an organization: ${page.url()}`);
	}
	mkdirSync(path.dirname(createdSpacesPath), { recursive: true });
	appendFileSync(createdSpacesPath, JSON.stringify({ tenantID, name }) + "\n");
}

export async function createSpaceAndSelect(page: Page, spaceName: string, documentTypes: string[] = []) {
	await goToSpaces(page);
	await openCreateSpaceDialog(page);
	await page.getByRole("textbox", { name: "Name" }).fill(spaceName);
	await page.getByRole("checkbox", { name: "Add me as space owner" }).check();
	for (const documentType of documentTypes) {
		await page.getByRole("checkbox", { name: documentType }).check();
	}
	rememberSpaceToCreate(page, spaceName);
	await page.getByRole("button", { name: "Create", exact: true }).click();
	await expect(page.getByRole("heading", { name: spaceName })).toBeVisible();
	await page
		.getByRole("link")
		.filter({ has: page.getByRole("heading", { name: spaceName, exact: true }) })
		.click();
	// wide screens open the Filters side sheet by default, which adds side_sheet to the query
	await expect(page).toHaveURL(/\/space\/[^/]+\/browse\/(\?.*)?$/);
}

export function fixturePath(fileName: string) {
	return path.join(process.cwd(), "e2e", "fixtures", fileName);
}

// expandMenu expands the navigation rail through its toggle and waits until it is expanded. The
// view transition that expands it hides the collapsed controls only after the click.
export async function expandMenu(toggle: Locator) {
	if (await toggle.getAttribute("aria-expanded") !== "true") await toggle.click();
	await expect(toggle).toHaveAttribute("aria-expanded", "true");
}

export async function uploadFileWithToolbar(
	page: Page,
	files: Parameters<Locator["setInputFiles"]>[0],
) {
	const menu = page.getByRole("button", { name: "Main menu", exact: true }).first();
	await expandMenu(menu);
	await page.getByRole("link", { name: /Upload file/ }).first().click();
	const dialog = page.getByRole("dialog").filter({ hasText: "File upload" });
	await expect(dialog).toBeVisible();
	await dialog.locator("input[type=file]").first().setInputFiles(files);
	await expect(dialog.getByText("Upload complete")).toBeVisible();
	await dialog.getByRole("button", { name: "Close dialog", exact: true }).click();
}

export function textFile(name: string, content = name) {
	return { name, mimeType: "text/plain", buffer: Buffer.from(content) };
}

export async function openSpaceMenu(page: Page) {
	await page.getByRole("button", { name: "menu" }).click();
}

export async function openCreateUserDialog(page: Page) {
	await page.getByRole("link", { name: /Create user/ }).first().click();
	await expect(page.getByRole("heading", { name: "Create user" })).toBeVisible();
}

export async function expectVisibleMenuEntries(page: Page, entries: string[]) {
	// the rail stays expanded on the next page once expanded
	const menu = page.getByRole("button", { name: "Main menu", exact: true }).first();
	await expandMenu(menu);
	const navigation = page.getByRole("navigation", { name: "Primary navigation" });
	for (const entry of entries) {
		// the selector entry of the current section is a button that opens the section menu
		await expect(
			navigation.getByRole("link", { name: entry, exact: true })
				.or(navigation.getByRole("button", { name: entry, exact: true })),
		).toBeVisible();
	}
}

export async function selectOptionByLabel(select: Locator, label: string) {
	await select.selectOption({ label });
}

// Side sheets open by default from the lg breakpoint (1200px), where they fit beside the
// content; on smaller screens they must be opened explicitly.
export function isLargeScreen(page: Page) {
	return (page.viewportSize()?.width ?? 0) >= 1200;
}

export async function openFiltersTab(page: Page, tab: "Document type" | "Fields" | "Tags") {
	const dialog = page.locator("#filtersDialog");
	if (!isLargeScreen(page)) {
		await page.getByRole("button", { name: "Filters", exact: true }).click();
	}
	await expect(dialog).toBeVisible();
	// the tab name includes the count badge while filters of the tab are active
	const tabLink = dialog.getByRole("tab", { name: new RegExp(String.raw`^${tab}( \d+)?$`) });
	await tabLink.click();
	await expect(tabLink).toHaveAttribute("aria-selected", "true");
	return dialog;
}

export async function openFileDetails(page: Page) {
	const details = page.getByRole("dialog").filter({
		has: page.getByRole("heading", { name: "Details", exact: true }),
	});
	if (!isLargeScreen(page)) {
		await page.getByRole("button", { name: "Show details", exact: true }).click();
	}
	await expect(details).toBeVisible();
	return details;
}
