import { chromium, type FullConfig, type Page } from "@playwright/test";
import { existsSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";

import { createdSpacesPath } from "./helpers";

type SpaceToDelete = { tenantID: string; name: string };

// globalTeardown deletes the Spaces the tests created, see rememberSpaceToCreate. A recorded
// Space that doesn't exist was not created, for example because its test failed before. Spaces
// that could not be deleted because the session was no longer valid stay recorded, so the next
// run deletes them.
async function globalTeardown(config: FullConfig) {
	if (!existsSync(createdSpacesPath)) {
		return;
	}
	const baseURL = config.projects[0]?.use.baseURL as string | undefined;
	if (!baseURL) {
		throw new Error("Missing baseURL in Playwright config");
	}

	const entries = [...new Set(readFileSync(createdSpacesPath, "utf8").split("\n").filter(Boolean))];
	const browser = await chromium.launch();
	const context = await browser.newContext({
		baseURL,
		ignoreHTTPSErrors: true,
		storageState: path.join(process.cwd(), "e2e/.auth/admin.json"),
	});
	const page = await context.newPage();
	const retryLater: string[] = [];
	const failures: string[] = [];
	for (const entry of entries) {
		const space = JSON.parse(entry) as SpaceToDelete;
		const result = await deleteSpace(page, space);
		if (result === "session expired") {
			retryLater.push(entry);
		} else if (result !== "deleted") {
			failures.push(`${space.name}: ${result}`);
		}
	}
	await browser.close();

	if (retryLater.length > 0) {
		writeFileSync(createdSpacesPath, retryLater.join("\n") + "\n");
		console.warn(`Could not delete ${retryLater.length} created Spaces without a valid session; the next run retries.`);
	} else {
		rmSync(createdSpacesPath);
	}
	if (failures.length > 0) {
		console.warn(`Could not delete ${failures.length} created Spaces: ${failures.join(", ")}`);
	}
}

// deleteSpace finds the Space by its name on the Spaces page of its organization and deletes it.
async function deleteSpace(page: Page, { tenantID, name }: SpaceToDelete): Promise<string> {
	const spacesPage = `/org/${tenantID}/spaces/`;
	await page.goto(`${spacesPage}?${new URLSearchParams({ q: name })}`);
	if (!new URL(page.url()).pathname.startsWith(spacesPage)) {
		return "session expired";
	}
	const heading = page.getByRole("heading", { name, exact: true });
	const cardLink = await page.locator("[hx-get]").filter({ has: heading }).last().getAttribute("hx-get", {
		timeout: 1_000,
	}).catch(() => null);
	if (!cardLink) {
		// not created, or deleted by its test
		return "deleted";
	}
	const spaceID = cardLink.match(/\/space\/([^/]+)\//)?.[1];
	if (!spaceID) {
		return `unexpected card link ${cardLink}`;
	}
	const response = await page.request.post("/-/spaces/delete-space-cmd", {
		form: { SpaceID: spaceID },
		headers: {
			"HX-Request": "true",
			// the command resolves the organization from the page it is sent from
			"HX-Current-URL": page.url(),
		},
		maxRedirects: 0,
	});
	if (response.headers()["hx-trigger"] === "spaceDeleted" || response.status() === 404) {
		return "deleted";
	}
	return `status ${response.status()}`;
}

export default globalTeardown;
