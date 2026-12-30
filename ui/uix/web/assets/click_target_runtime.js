// List items, table rows, and cards load their target on a click anywhere on them. A link or a
// focusable element inside gives keyboards, screen readers, and "open in a new tab" the same target.
(() => {
	window.simpledmsFollowRowLink = event => {
		if (event.ctrlKey || event.metaKey || event.shiftKey) {
			// the browser opens the link in a new tab or window, the surrounding target must not load it too
			event.stopPropagation();
			return;
		}
		// The click bubbles to the surrounding target, which loads it with its own HTMX attributes.
		event.preventDefault();
		// A click on a link doesn't activate the label around it.
		const radio = event.currentTarget.closest('label')?.control;
		if (radio) radio.checked = true;
	};

	// A click marks its row at once. If the file cannot be opened, the mark returns to the row of the
	// open file. The map holds the row that was marked before for each row that is being opened.
	const markedBefore = new WeakMap();
	document.addEventListener('click', event => {
		const radio = event.target.closest?.('label')?.control;
		if (radio?.type !== 'radio' || event.target === radio) return;
		const marked = document.querySelector(`input[type=radio][name="${CSS.escape(radio.name)}"]:checked`);
		if (marked === radio) return;
		markedBefore.set(radio, markedBefore.has(marked) ? markedBefore.get(marked) : marked);
	}, true);
	document.addEventListener('htmx:afterRequest', event => {
		const radio = event.detail.elt.closest?.('label')?.control;
		if (!radio || !markedBefore.has(radio)) return;
		const before = markedBefore.get(radio);
		markedBefore.delete(radio);
		if (event.detail.successful || !radio.checked) return;
		radio.checked = false;
		if (before?.isConnected) before.checked = true;
	});

	window.simpledmsActivateOnKey = event => {
		if (event.target !== event.currentTarget || (event.key !== 'Enter' && event.key !== ' ')) return;
		event.preventDefault();
		event.currentTarget.click();
	};

	window.simpledmsHandleMenuKey = event => {
		if (!event.target.matches('[data-menu-option][tabindex]')) return;
		if (event.key === 'Enter' || event.key === ' ') {
			event.preventDefault();
			event.target.click();
			return;
		}
		const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
		if (!step) return;
		event.preventDefault();
		const options = [...event.currentTarget.querySelectorAll('[data-menu-option][tabindex]')]
			.filter(option => option.closest('menu') === event.currentTarget);
		const next = options.indexOf(event.target) + step;
		options[(next + options.length) % options.length]?.focus();
	};
})();
