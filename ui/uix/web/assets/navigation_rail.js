import { Idiomorph } from './vendor/idiomorph/dist/idiomorph-ext.esm.js';

(function () {
	if (window.__simpleDMSNavigationRailRuntimeLoaded) {
		return;
	}
	window.__simpleDMSNavigationRailRuntimeLoaded = true;

	// Fields that save themselves are reloaded after each save. A field that the user is still
	// editing must keep its value until it was sent, otherwise the edit gets lost.
	const unsavedFields = new Set();
	const isSelfSavingField = (elem) => elem instanceof Element
		&& elem.matches('input[hx-post]:not([type=checkbox], [type=radio]), textarea[hx-post]');
	const hasDelayedSave = (elem) => isSelfSavingField(elem) && elem.matches('[hx-trigger*=saveNow]');
	const editedURLs = new WeakMap();
	document.addEventListener('input', (e) => {
		if (!isSelfSavingField(e.target)) return;
		unsavedFields.add(e.target);
		editedURLs.set(e.target, location.href);
	}, true);

	// What the user requests during a save would show the old value, or remove the field together
	// with a newer value that waits for the running save. It starts after the save.
	const savingFields = new Map();
	let heldRequests = [];
	document.addEventListener('htmx:beforeSend', (e) => {
		const { elt: field, xhr } = e.detail;
		unsavedFields.delete(field);
		if (!hasDelayedSave(field)) return;
		savingFields.set(xhr, field);
		xhr.addEventListener('loadend', () => {
			savingFields.delete(xhr);
			if ((xhr.status < 200 || xhr.status > 299) && field.isConnected) unsavedFields.add(field);
			if (savingFields.size > 0) return;
			const issueRequests = heldRequests;
			heldRequests = [];
			issueRequests.forEach((issueRequest) => issueRequest());
		});
	});
	document.addEventListener('htmx:confirm', (e) => {
		if (savingFields.size === 0 || hasDelayedSave(e.detail.elt) || e.defaultPrevented) return;
		e.preventDefault();
		heldRequests.push(e.detail.issueRequest);
	});

	// A save that waits for a pause while typing is dropped when its field is removed, for example
	// by opening another tab or file. Leaving the field saves at once, but not while the mouse
	// button is down: the reload after the save would replace the clicked element, and the browser
	// sends no click for it.
	let isPointerDown = false;
	const leftFields = new Set();
	const saveLeftFields = () => {
		const fields = [...leftFields];
		leftFields.clear();
		fields.forEach((field) => field.dispatchEvent(new CustomEvent('saveNow')));
	};
	// The value on the server, while the field keeps what the user typed, such as 12.5 for 12.50.
	const savedValues = new WeakMap();
	document.addEventListener('focusout', (e) => {
		const field = e.target;
		if (!isSelfSavingField(field)) return;
		// An incomplete date cannot be saved.
		if (field.validity.badInput) {
			unsavedFields.delete(field);
			field.value = savedValues.get(field) ?? field.defaultValue;
		} else if (unsavedFields.has(field)) {
			leftFields.add(field);
			if (!isPointerDown) saveLeftFields();
		} else if (savedValues.has(field) && ![...savingFields.values()].includes(field)) {
			field.value = savedValues.get(field);
		}
	});
	document.addEventListener('pointerdown', (e) => {
		if (e.button === 0) isPointerDown = true;
	}, true);
	['pointerup', 'pointercancel'].forEach((name) => document.addEventListener(name, () => {
		isPointerDown = false;
		saveLeftFields();
	}, true));
	document.addEventListener('htmx:beforeRequest', (e) => {
		const field = e.detail.elt;
		if (!hasDelayedSave(field)) return;
		if (isPointerDown) {
			leftFields.add(field);
			e.preventDefault();
			return;
		}
		// An empty number or date removes the value, and in the tab "Fields" also its input. While
		// the user is in the field, it is only a step on the way to the next value, like 1.234 on
		// the way to 1.234,50 and the year 0020 on the way to 2026.
		const isUnfinished = field.matches('[name=NumberValue], [name=MoneyValue], [name=DateValue]')
			&& (field.value === ''
				|| (field.name === 'MoneyValue' && /[.,]\d{3}$/.test(field.value))
				|| (field.name === 'DateValue' && field.value.startsWith('0')));
		if (field.validity.badInput || (isUnfinished && field === document.activeElement)) {
			e.preventDefault();
		}
	});
	// Leaving the page ends its requests, so the values are sent on their own. The address has
	// already changed when the user goes back.
	const saveInBackground = (fields) => fields.forEach((field) => {
		unsavedFields.delete(field);
		if (!field.isConnected || !hasDelayedSave(field) || field.validity.badInput) return;
		const values = JSON.parse(field.getAttribute('hx-vals') ?? '{}');
		fetch(field.getAttribute('hx-post'), {
			method: 'POST',
			keepalive: true,
			headers: { 'HX-Request': 'true', 'HX-Current-URL': editedURLs.get(field) ?? location.href },
			body: new URLSearchParams({ ...values, [field.name]: field.value }),
		}).catch(() => {});
	});
	window.addEventListener('pagehide', () =>
		saveInBackground([...unsavedFields, ...savingFields.values()]));
	window.addEventListener('popstate', (e) => {
		// A link within the page, such as #note, also raises this event. htmx then leaves the page
		// as it is.
		if (!e.state?.htmx) return;
		saveInBackground([...unsavedFields]);
		// They belong to the page that the user leaves.
		document.querySelectorAll('dialog[open]:not(.js-side-sheet-dialog, [closedby=none])')
			.forEach((dialog) => dialog.close());
	});

	// htmx reports the events of an answer at the element that sent the request. If the answer to
	// another request has replaced it in the meantime, nobody would hear them.
	document.addEventListener('htmx:beforeSend', (e) => {
		const { elt, xhr } = e.detail;
		xhr.addEventListener('readystatechange', () => {
			if (xhr.readyState !== XMLHttpRequest.DONE || elt.isConnected) return;
			const header = xhr.getResponseHeader('HX-Trigger') ?? '';
			const events = header.startsWith('{')
				? Object.entries(JSON.parse(header))
				: header.split(',').map((name) => [name.trim()]);
			events
				// they mean the dialog that sent the request
				.filter(([name]) => name && name !== 'closeDialog' && name !== 'closeSideSheet')
				.forEach(([name, detail]) => window.htmx.trigger(document.body, name, detail));
		});
	});

	const isBeingEdited = (oldNode, newNode) => isSelfSavingField(oldNode)
		&& (unsavedFields.has(oldNode) || oldNode === document.activeElement)
		&& oldNode.getAttribute('hx-post') === newNode.getAttribute('hx-post')
		&& oldNode.getAttribute('hx-vals') === newNode.getAttribute('hx-vals');

	// Morph server-owned destinations normally, but carry client-owned expansion
	// into the incoming nodes before layout can observe a collapsed rail.
	Idiomorph.defaults.callbacks.beforeNodeMorphed = (oldNode, newNode) => {
		if (!(oldNode instanceof Element) || !(newNode instanceof Element)) return;
		if (isBeingEdited(oldNode, newNode)) {
			savedValues.set(oldNode, newNode.defaultValue);
			return false;
		}
		savedValues.delete(oldNode);
		if (oldNode.matches('.js-navigation-rail')) {
			newNode.classList.toggle('navigation-rail-expanded',
				oldNode.classList.contains('navigation-rail-expanded'));
			newNode.dataset.expanded = oldNode.dataset.expanded;
			newNode.toggleAttribute('data-modal-open', oldNode.dataset.modalOpen !== undefined);
		}
		if (oldNode.matches('.js-navigation-rail-group')) {
			newNode.dataset.collapsed = oldNode.dataset.collapsed;
		}
		if (oldNode.matches('#tagAssignmentList details, #subTagAssignmentList details, dialog.js-side-sheet-dialog')) {
			newNode.toggleAttribute('open', oldNode.hasAttribute('open'));
		}
		// A docked side sheet has given up this class, because messages would open in it, see Dialog.
		if (oldNode.matches('dialog.js-side-sheet-dialog') && newNode.matches('dialog')) {
			newNode.classList.toggle('js-dialog', oldNode.classList.contains('js-dialog'));
		}
	};

	const defaultStorageKey = 'simpledms.navigationRail.expanded';
	const expandedMediaQuery = window.matchMedia('(min-width: 600px)');

	const isCompact = () => !expandedMediaQuery.matches;

	const storageGet = (key) => {
		try {
			return window.localStorage.getItem(key);
		} catch (_) {
			return null;
		}
	};

	const storageSet = (key, value) => {
		try {
			window.localStorage.setItem(key, value);
		} catch (_) {
			// Local UI preference only. Ignore unavailable storage.
		}
	};

	const railStorageKey = (rail) => rail.dataset.navigationRailStorageKey || defaultStorageKey;
	const groupStorageKey = (rail, group) => `${railStorageKey(rail)}.group.${group.dataset.navigationRailGroupKey}`;

	const forEachRailToggle = (rail, callback) => {
		document.querySelectorAll('.js-navigation-rail-toggle').forEach((toggle) => {
			const toggleRail = toggle.closest('.js-navigation-rail');
			const targetID = toggle.dataset.navigationRailTarget || toggle.getAttribute('aria-controls');
			if (toggleRail === rail || targetID === rail.id) {
				callback(toggle);
			}
		});
	};

	const railForToggle = (toggle) => {
		const rail = toggle.closest('.js-navigation-rail');
		if (rail) {
			return rail;
		}
		const targetID = toggle.dataset.navigationRailTarget || toggle.getAttribute('aria-controls');
		if (!targetID) {
			return null;
		}
		return document.getElementById(targetID);
	};

	const setExpanded = (rail, expanded, persist = true) => {
		if (isCompact()) {
			persist = false;
		}
		rail.classList.toggle('navigation-rail-expanded', expanded);
		rail.dataset.expanded = expanded ? 'true' : 'false';
		rail.toggleAttribute('data-modal-open', isCompact() && expanded);

		forEachRailToggle(rail, (toggle) => {
			toggle.setAttribute('aria-expanded', expanded ? 'true' : 'false');
			toggle.querySelectorAll('.js-navigation-rail-toggle-icon').forEach((icon) => {
				icon.textContent = expanded ? 'menu_open' : 'menu';
			});
		});
		rail.querySelectorAll('.js-navigation-rail-toggle-icon').forEach((icon) => {
			icon.textContent = expanded ? 'menu_open' : 'menu';
		});

		if (persist) {
			storageSet(railStorageKey(rail), expanded ? 'true' : 'false');
		}
	};

	const setGroupCollapsed = (group, collapsed, persist = true) => {
		group.dataset.collapsed = collapsed ? 'true' : 'false';
		group.querySelectorAll(':scope > .js-navigation-rail-group-toggle').forEach((toggle) => {
			toggle.setAttribute('aria-expanded', collapsed ? 'false' : 'true');
		});
		group.querySelectorAll(':scope > .js-navigation-rail-group-toggle .js-navigation-rail-group-icon').forEach((icon) => {
			icon.textContent = collapsed ? 'keyboard_arrow_down' : 'keyboard_arrow_up';
		});

		const rail = group.closest('.js-navigation-rail');
		if (persist && rail && group.dataset.navigationRailGroupKey) {
			storageSet(groupStorageKey(rail, group), collapsed ? 'true' : 'false');
		}
	};

	const initGroup = (rail, group) => {
		let collapsed = group.dataset.collapsed === 'true';
		if (group.dataset.navigationRailGroupKey) {
			const stored = storageGet(groupStorageKey(rail, group));
			if (stored === 'true' || stored === 'false') {
				collapsed = stored === 'true';
			}
		}
		setGroupCollapsed(group, collapsed, false);
	};

	const initRail = (rail) => {
		const expanded = !isCompact() && storageGet(railStorageKey(rail)) === 'true';
		setExpanded(rail, expanded, false);
		rail.querySelectorAll('.js-navigation-rail-group').forEach((group) => initGroup(rail, group));
	};

	const initRails = (root = document) => {
		let initializedRail = false;
		if (root.matches && root.matches('.js-navigation-rail')) {
			initRail(root);
			initializedRail = true;
		}
		if (root.querySelectorAll) {
			root.querySelectorAll('.js-navigation-rail').forEach((rail) => {
				initRail(rail);
				initializedRail = true;
			});
		}
		if (!initializedRail && root.querySelector && root.querySelector('.js-navigation-rail-toggle')) {
			document.querySelectorAll('.js-navigation-rail').forEach((rail) => {
				setExpanded(rail, rail.classList.contains('navigation-rail-expanded'), false);
			});
		}
		if (!initializedRail) {
			const rail = document.querySelector('.js-navigation-rail');
			if (rail) {
				setExpanded(rail, rail.classList.contains('navigation-rail-expanded'), false);
			}
		}
	};

	document.addEventListener('click', (event) => {
		const toggle = event.target.closest('.js-navigation-rail-toggle');
		if (toggle) {
			const rail = railForToggle(toggle);
			if (!rail) {
				return;
			}
			event.preventDefault();
			const toggleRail = () =>
				setExpanded(rail, !rail.classList.contains('navigation-rail-expanded'));
			// On compact screens, the rail opens over the page and moves nothing.
			if (isCompact()) {
				toggleRail();
			} else {
				_layoutTransition(toggleRail);
			}
			return;
		}

		const scrim = event.target.closest('.js-navigation-rail-scrim');
		if (scrim) {
			const rail = scrim.closest('.js-navigation-rail');
			if (!rail) {
				return;
			}
			event.preventDefault();
			setExpanded(rail, false, false);
			return;
		}

		const groupToggle = event.target.closest('.js-navigation-rail-group-toggle');
		if (groupToggle) {
			const group = groupToggle.closest('.js-navigation-rail-group');
			if (!group) {
				return;
			}
			event.preventDefault();
			setGroupCollapsed(group, group.dataset.collapsed !== 'true');
			return;
		}

		// Controls that open a popup, such as the selector's menu, keep the rail open; the
		// menu's items are the destinations.
		const destination = event.target.closest('.js-navigation-rail a, .js-navigation-rail button');
		if (!destination || destination.matches('[aria-haspopup]') || !isCompact()) {
			return;
		}
		const rail = destination.closest('.js-navigation-rail');
		if (rail && rail.classList.contains('navigation-rail-expanded')) {
			setExpanded(rail, false, false);
		}
	});

	document.addEventListener('keydown', (event) => {
		if (event.key !== 'Escape' || !isCompact()) {
			return;
		}
		document.querySelectorAll('.js-navigation-rail.navigation-rail-expanded').forEach((rail) => {
			setExpanded(rail, false, false);
		});
	});

	// The library can only be imported while a Space has no document types.
	document.addEventListener('documentTypeCreated', () => {
		document.querySelectorAll('.js-navigation-rail [hx-post*="/import-document-types-from-library-dialog"]')
			.forEach((button) => button.remove());
	});

	expandedMediaQuery.addEventListener('change', () => initRails());
	document.addEventListener('DOMContentLoaded', () => initRails());
	// htmx fires htmx:afterProcessNode for every element it sets up. Only rails and their
	// toggles need setting up, and initRails searches the whole document, so skip the others;
	// running it per element made large pages take quadratic time to load.
	const railOrToggleSelector = '.js-navigation-rail, .js-navigation-rail-toggle';
	document.addEventListener('htmx:afterProcessNode', (event) => {
		const elt = event.detail.elt;
		if (elt.matches?.(railOrToggleSelector) || elt.querySelector?.(railOrToggleSelector)) {
			initRails(elt);
		}
	});
	document.addEventListener('htmx:afterSwap', (event) => initRails(event.detail.elt));
	initRails();
})();
