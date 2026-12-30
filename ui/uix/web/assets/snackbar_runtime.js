(function() {
	function snackbarTarget() {
		var activeElement = document.activeElement;
		if (activeElement && typeof activeElement.closest === "function") {
			var activeDialog = activeElement.closest("dialog[open].js-dialog");
			if (activeDialog) {
				return activeDialog;
			}
		}

		var openDialogs = document.querySelectorAll("dialog[open].js-dialog:not(:has(dialog[open].js-dialog))");
		if (openDialogs.length > 0) {
			return openDialogs[openDialogs.length - 1];
		}

		return document.body;
	}

	window.simpledmsMountSnackbar = function(snackbarRoot, autoDismissTimeoutInMs) {
		if (!snackbarRoot) {
			return function() {};
		}

		document.dispatchEvent(new CustomEvent("closeAllSnackbars", {}));

		var observer = null;
		var timeoutID = null;
		var isClosed = false;
		var dismissTimeoutInMs = typeof autoDismissTimeoutInMs === "number" ? autoDismissTimeoutInMs : 5000;
		var snackbar = snackbarRoot.querySelector(".js-snackbar");

		var closeSnackbar = function() {
			if (isClosed) {
				return;
			}

			isClosed = true;
			document.removeEventListener("closeAllSnackbars", closeSnackbar);
			if (timeoutID !== null) {
				clearTimeout(timeoutID);
			}
			if (observer !== null) {
				observer.disconnect();
			}
			if (snackbar) {
				snackbar.remove();
			}
			snackbarRoot.remove();
		};

		document.addEventListener("closeAllSnackbars", closeSnackbar);

		var initialTarget = snackbarTarget();
		if (snackbarRoot.parentElement !== initialTarget) {
			initialTarget.appendChild(snackbarRoot);
		}

		if (snackbar) {
			snackbar.addEventListener("click", closeSnackbar);
			if (typeof snackbar.showPopover === "function" && !snackbar.matches(":popover-open")) {
				snackbar.showPopover();
			}
		}

		observer = new IntersectionObserver(function(entries) {
			entries.forEach(function(entry) {
				if (!entry.isIntersecting) {
					var target = snackbarTarget();
					if (target) {
						target.appendChild(snackbarRoot);
					}
				}
			});
		});
		observer.observe(snackbarRoot);

		if (dismissTimeoutInMs > 0) {
			timeoutID = setTimeout(closeSnackbar, dismissTimeoutInMs);
		}

		return closeSnackbar;
	};

	// Shows a message of the browser, such as a failed request; duplicates the markup of
	// snackbar.gohtml.
	window.simpledmsShowClientSnackbar = function(message, options) {
		if (!message) {
			return;
		}

		var opts = options || {};
		var isError = opts.isError === true;
		var wrapper = document.createElement("div");
		wrapper.id = opts.id || ("simpledms-client-snackbar-" + Date.now().toString(36) + Math.random().toString(36).slice(2, 8));

		var snackbar = document.createElement("div");
		snackbar.setAttribute("popover", "manual");
		snackbar.setAttribute("role", isError ? "alert" : "status");
		snackbar.className = "js-snackbar bottom-24 flex top-auto group mx-auto left-4 right-4 max-w-md drop-shadow rounded-xs p-0 hover:cursor-pointer " +
			(isError ? "bg-error-container" : "bg-inverse-surface");

		var inner = document.createElement("div");
		inner.className = "flex min-h-12 items-center justify-center gap-x-4 px-4 py-3.5 " +
			(isError ? "state-layer-on-error-container text-on-error-container" : "state-layer-inverse-primary text-inverse-on-surface");

		if (isError) {
			var icon = document.createElement("i");
			icon.setAttribute("aria-hidden", "true");
			icon.className = "material-symbols-outlined size-6 shrink-0";
			icon.textContent = "error";
			inner.appendChild(icon);
		}

		var text = document.createElement("div");
		text.className = "body-md" + (isError ? "" : " group-hover:text-inverse-primary");
		text.textContent = message;

		inner.appendChild(text);
		snackbar.appendChild(inner);
		wrapper.appendChild(snackbar);

		var target = snackbarTarget();
		if (!target) {
			target = document.body;
		}
		target.appendChild(wrapper);

		return window.simpledmsMountSnackbar(
			wrapper,
			opts.autoDismissTimeoutInMs || (isError ? 10000 : 5000),
		);
	};

	// The error of an earlier attempt would look like the result of the one that succeeded.
	document.addEventListener("htmx:beforeOnLoad", function(event) {
		var triggeringEvent = event.detail.requestConfig.triggeringEvent;
		if (event.detail.xhr.status >= 400 || !triggeringEvent || triggeringEvent.type !== "submit") {
			return;
		}
		document.querySelectorAll(".js-snackbar[role=alert]").forEach(function(snackbar) {
			snackbar.click();
		});
	});

	// These headers replace the page before the snackbar of the response can be shown, so the next
	// page shows it instead.
	var navigationHeaders = ["HX-Redirect", "HX-Refresh", "HX-Location"];
	var pendingSnackbarKey = "simpledms:pending-snackbar";

	document.addEventListener("htmx:beforeOnLoad", function(event) {
		var xhr = event.detail.xhr;
		if (!navigationHeaders.some(function(name) { return xhr.getResponseHeader(name); })) {
			return;
		}
		var snackbar = new DOMParser()
			.parseFromString(xhr.responseText, "text/html")
			.querySelector(".js-snackbar");
		var text = snackbar && snackbar.querySelector(".body-md");
		if (!text) {
			return;
		}
		try {
			sessionStorage.setItem(pendingSnackbarKey, JSON.stringify({
				message: text.textContent.trim(),
				isError: snackbar.getAttribute("role") === "alert",
			}));
		} catch (err) {
			console.warn("could not keep the message for the next page", err);
		}
	});

	function showPendingSnackbar() {
		try {
			var pending = JSON.parse(sessionStorage.getItem(pendingSnackbarKey) || "null");
			sessionStorage.removeItem(pendingSnackbarKey);
			if (pending) {
				window.simpledmsShowClientSnackbar(pending.message, { isError: pending.isError });
			}
		} catch (err) {
			console.warn("could not show the message of the previous page", err);
		}
	}

	// The result of an SSO sign-in is passed in the URL, see sso_notice.go. A reload must not repeat it.
	function removeSSONoticeFromURL() {
		var url = new URL(window.location.href);
		if (url.searchParams.has("sso")) {
			url.searchParams.delete("sso");
			window.history.replaceState(window.history.state, "", url);
		}
	}

	document.addEventListener("DOMContentLoaded", removeSSONoticeFromURL);
	document.addEventListener("DOMContentLoaded", showPendingSnackbar);
	// HX-Location loads the next page without leaving the document.
	document.addEventListener("htmx:pushedIntoHistory", showPendingSnackbar);

	async function copyTextToClipboard(value) {
		if (navigator.clipboard && window.isSecureContext) {
			try {
				await navigator.clipboard.writeText(value);
				return;
			} catch (err) {
				// Fall back to execCommand below.
			}
		}

		var textarea = document.createElement("textarea");
		textarea.value = value;
		textarea.setAttribute("readonly", "readonly");
		textarea.style.position = "fixed";
		textarea.style.opacity = "0";
		// Everything outside of an open modal dialog is inert and cannot be selected.
		snackbarTarget().appendChild(textarea);
		textarea.select();
		var copied = document.execCommand("copy");
		textarea.remove();
		if (!copied) {
			throw new Error("copy failed");
		}
	}

	window.simpledmsCopyTextToClipboard = function(value, copiedMessage, failedMessage) {
		copyTextToClipboard(value).then(function() {
			window.simpledmsShowClientSnackbar(copiedMessage);
		}).catch(function() {
			window.simpledmsShowClientSnackbar(failedMessage, { isError: true });
		});
	};
})();
