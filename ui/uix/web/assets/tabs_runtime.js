// Scrollable tab rows: keeps the active tab in view and tells js-tab-row in tailwind.css how much
// is hidden beyond each end, which the row then fades out toward.
(() => {
	const prefersReducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
	// A swap can replace a row, so its scroll position is carried over by its tab bar's ID.
	const scrollPositions = new Map();
	// The active tab and the widths for which a row was last scrolled; users may scroll away from
	// the active tab afterwards.
	const shownStates = new WeakMap();

	const updateFades = row => {
		const hiddenEnd = row.scrollWidth - row.clientWidth - row.scrollLeft;
		row.style.setProperty('--tabs-hidden-start', `${Math.max(0, row.scrollLeft)}px`);
		row.style.setProperty('--tabs-hidden-end', `${Math.max(0, hiddenEnd)}px`);
	};

	const showActiveTab = row => {
		if (!row.clientWidth) return;
		const tabs = Array.from(row.querySelectorAll('[role="tab"]'));
		const activeTab = tabs.find(tab => tab.getAttribute('aria-selected') === 'true');
		const state = [tabs.indexOf(activeTab), row.clientWidth, row.scrollWidth].join();
		if (activeTab && shownStates.get(row) !== state) {
			const position = scrollPositions.get(row.parentElement.id);
			const isFirstShown = position === undefined;
			if (!shownStates.has(row) && !isFirstShown) row.scrollLeft = position;
			activeTab.scrollIntoView({
				block: 'nearest',
				inline: 'nearest',
				behavior: isFirstShown || prefersReducedMotion.matches ? 'instant' : 'smooth',
			});
			scrollPositions.set(row.parentElement.id, row.scrollLeft);
			shownStates.set(row, state);
		}
		updateFades(row);
	};

	// Also covers rows in side sheets that open later and badges that widen a tab.
	const resizeObserver = new ResizeObserver(entries => {
		new Set(entries.map(({ target }) => target.closest('.js-tab-row')))
			.forEach(row => row && showActiveTab(row));
	});

	// Touch screens swipe the row natively; this lets a mouse pull it the same way.
	const enableMouseDrag = row => {
		const dragThreshold = 5;
		let drag = null;
		let hasDragged = false;
		row.addEventListener('pointerdown', event => {
			hasDragged = false;
			if (event.pointerType !== 'mouse' || event.button !== 0) return;
			if (row.scrollWidth <= row.clientWidth) return;
			drag = { x: event.clientX, scrollLeft: row.scrollLeft };
		});
		row.addEventListener('pointermove', event => {
			if (!drag) return;
			// The button can be released outside the row before the drag has captured the pointer.
			if (!(event.buttons & 1)) {
				drag = null;
				return;
			}
			const distance = event.clientX - drag.x;
			if (!hasDragged) {
				if (Math.abs(distance) < dragThreshold) return;
				hasDragged = true;
				row.setPointerCapture(event.pointerId);
				row.toggleAttribute('data-dragging', true);
			}
			row.scrollLeft = drag.scrollLeft - distance;
		});
		row.addEventListener('lostpointercapture', () => {
			drag = null;
			row.removeAttribute('data-dragging');
		});
		row.addEventListener('pointerup', () => { drag = null; });
		// Tabs can be links, whose native drag would end the pull.
		row.addEventListener('dragstart', event => event.preventDefault());
		// Releasing the mouse on a tab ends the pull and must not switch to that tab.
		row.addEventListener('click', event => {
			if (!hasDragged) return;
			hasDragged = false;
			event.preventDefault();
			event.stopPropagation();
		}, true);
	};

	const observedRows = new WeakSet();
	const observe = row => {
		if (observedRows.has(row)) return;
		observedRows.add(row);
		resizeObserver.observe(row);
		resizeObserver.observe(row.querySelector('[role="tablist"]'));
		row.addEventListener('scroll', () => {
			scrollPositions.set(row.parentElement.id, row.scrollLeft);
			updateFades(row);
		}, { passive: true });
		enableMouseDrag(row);
		// A mouse wheel only scrolls vertically, which the row cannot.
		row.addEventListener('wheel', event => {
			if (event.ctrlKey || event.shiftKey || Math.abs(event.deltaY) <= Math.abs(event.deltaX)) return;
			const previous = row.scrollLeft;
			const pixelsPerUnit = event.deltaMode === WheelEvent.DOM_DELTA_PIXEL ? 1 : 16;
			row.scrollLeft += event.deltaY * pixelsPerUnit;
			// At its end, the row leaves the wheel to the content around it.
			if (row.scrollLeft !== previous) event.preventDefault();
		}, { passive: false });
	};

	const update = () => {
		document.querySelectorAll('.js-tab-row').forEach(row => {
			observe(row);
			showActiveTab(row);
		});
	};

	document.addEventListener('htmx:afterSwap', update);
	document.addEventListener('htmx:historyRestore', update);
	update();
})();
