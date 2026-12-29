(function() {
	function base64URLToArrayBuffer(base64url) {
		const padding = "=".repeat((4 - (base64url.length % 4)) % 4)
		const base64 = (base64url + padding).replace(/-/g, "+").replace(/_/g, "/")
		const binary = atob(base64)
		const bytes = new Uint8Array(binary.length)

		for (let i = 0; i < binary.length; i++) {
			bytes[i] = binary.charCodeAt(i)
		}

		return bytes.buffer
	}

	function arrayBufferToBase64URL(buffer) {
		const bytes = new Uint8Array(buffer)
		let binary = ""

		for (let i = 0; i < bytes.byteLength; i++) {
			binary += String.fromCharCode(bytes[i])
		}

		return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "")
	}

	function toJSONCredential(credential) {
		const response = {
			clientDataJSON: arrayBufferToBase64URL(credential.response.clientDataJSON),
		}

		if (credential.response.attestationObject) {
			response.attestationObject = arrayBufferToBase64URL(credential.response.attestationObject)
		}

		if (credential.response.authenticatorData) {
			response.authenticatorData = arrayBufferToBase64URL(credential.response.authenticatorData)
		}

		if (credential.response.signature) {
			response.signature = arrayBufferToBase64URL(credential.response.signature)
		}

		if (credential.response.userHandle) {
			response.userHandle = arrayBufferToBase64URL(credential.response.userHandle)
		}

		return {
			id: credential.id,
			rawId: arrayBufferToBase64URL(credential.rawId),
			type: credential.type,
			response: response,
			clientExtensionResults: credential.getClientExtensionResults ? credential.getClientExtensionResults() : {},
			authenticatorAttachment: credential.authenticatorAttachment,
		}
	}

	function decodeAssertionOptions(options) {
		const decoded = JSON.parse(JSON.stringify(options))
		decoded.challenge = base64URLToArrayBuffer(decoded.challenge)

		if (Array.isArray(decoded.allowCredentials)) {
			decoded.allowCredentials = decoded.allowCredentials.map((credential) => {
				return {
					...credential,
					id: base64URLToArrayBuffer(credential.id),
				}
			})
		}

		return decoded
	}

	function decodeCreationOptions(options) {
		const decoded = JSON.parse(JSON.stringify(options))
		decoded.challenge = base64URLToArrayBuffer(decoded.challenge)
		decoded.user.id = base64URLToArrayBuffer(decoded.user.id)

		if (Array.isArray(decoded.excludeCredentials)) {
			decoded.excludeCredentials = decoded.excludeCredentials.map((credential) => {
				return {
					...credential,
					id: base64URLToArrayBuffer(credential.id),
				}
			})
		}

		return decoded
	}

	// PasskeyError carries a translated message for the user. Other errors, such as those of the
	// browser, have a technical message and are replaced by a general one.
	class PasskeyError extends Error {}

	function passkeyMessage(key) {
		return document.getElementById("passkey-runtime-messages")?.dataset[key] || ""
	}

	function passkeyErrorMessage(err, messageKeys) {
		if (err instanceof PasskeyError && err.message) {
			return err.message
		}
		const errorName = err instanceof DOMException ? err.name : ""
		if (errorName === "NotAllowedError" || errorName === "AbortError") {
			return passkeyMessage(messageKeys.cancelled)
		}
		if (errorName === "InvalidStateError" && messageKeys.alreadyRegistered) {
			return passkeyMessage(messageKeys.alreadyRegistered)
		}
		console.error(err)
		return passkeyMessage(messageKeys.failed)
	}

	function showPasskeyError(message) {
		window.simpledmsShowClientSnackbar(message, { isError: true })
	}

	async function passkeyRequest(url, payload = {}) {
		const response = await fetch(url, {
			method: "POST",
			headers: {
				"Accept": "application/json",
				"Content-Type": "application/json",
			},
			credentials: "same-origin",
			body: JSON.stringify(payload),
		})

		const contentType = response.headers.get("content-type") || ""

		if (!response.ok) {
			const json = contentType.includes("application/json")
				? await response.json().catch(() => ({}))
				: {}
			throw new PasskeyError(json.localizedMessage || json.message || "")
		}

		if (contentType.includes("application/json")) {
			return response.json()
		}

		return {}
	}

	function ensurePasskeySupport() {
		if (!window.PublicKeyCredential || !navigator.credentials) {
			throw new PasskeyError(passkeyMessage("passkeysUnsupported"))
		}
	}

	function dispatchAccountUpdated() {
		document.body.dispatchEvent(
			new CustomEvent("accountUpdated", {
				bubbles: true,
			}),
		)
	}

	window.simpledmsShowRecoveryCodes = function(recoveryCodesToken) {
		const htmxInstance = window.htmx
		if (!htmxInstance || typeof htmxInstance.ajax !== "function") {
			return Promise.reject(new PasskeyError(passkeyMessage("backupCodesUnavailable")))
		}

		const existingDialog = document.getElementById("passkeyRecoveryCodesDialog")
		if (existingDialog) {
			existingDialog.close()
			existingDialog.remove()
		}

		return htmxInstance
			.ajax("POST", "/-/auth/passkey-recovery-codes-dialog?wrapper=dialog", {
				target: document.body,
				swap: "beforeend",
				values: {
					Token: recoveryCodesToken,
				},
			})
			.then(() => {
				const dialog = document.getElementById("passkeyRecoveryCodesDialog")
				if (!dialog) {
					throw new PasskeyError(passkeyMessage("backupCodesUnavailable"))
				}

				return new Promise((resolve) => {
					dialog.addEventListener(
						"close",
						() => {
							resolve()
						},
						{
							once: true,
						},
					)
				})
			})
	}

	async function passkeyAssertion() {
		ensurePasskeySupport()

		const beginPayload = await passkeyRequest("/-/auth/passkey-sign-in-begin-cmd")
		const assertion = await navigator.credentials.get({
			publicKey: decodeAssertionOptions(beginPayload.options.publicKey),
		})
		if (!assertion) {
			throw new DOMException("no passkey was selected", "AbortError")
		}

		return {
			challengeId: beginPayload.challengeId,
			credential: toJSONCredential(assertion),
		}
	}

	// simpledmsPasskeyProof returns the value of the field "IdentityConfirmation" for one request.
	window.simpledmsPasskeyProof = async function() {
		try {
			return "passkey:" + JSON.stringify(await passkeyAssertion())
		} catch (err) {
			throw new PasskeyError(passkeyErrorMessage(err, {
				cancelled: "confirmationCancelled",
				failed: "confirmationFailed",
			}))
		}
	}

	window.simpledmsPasskeySignIn = async function(event) {
		if (event) {
			event.preventDefault()
		}

		try {
			const finishPayload = await passkeyRequest(
				"/-/auth/passkey-sign-in-finish-cmd",
				await passkeyAssertion(),
			)

			if (finishPayload.redirect) {
				window.location.assign(finishPayload.redirect)
				return
			}

			window.location.reload()
		} catch (err) {
			showPasskeyError(passkeyErrorMessage(err, { cancelled: "signInCancelled", failed: "signInFailed" }))
		}
	}

	window.simpledmsPasskeyRegister = async function(passkeyName = "", dialogID = "", identityConfirmation = "") {
		try {
			ensurePasskeySupport()

			const beginPayload = await passkeyRequest("/-/auth/passkey-register-begin-cmd", {
				identityConfirmation,
			})

			const attestation = await navigator.credentials.create({
				publicKey: decodeCreationOptions(beginPayload.options.publicKey),
			})

			if (!attestation) {
				throw new PasskeyError(passkeyMessage("registrationCancelled"))
			}

			const finishPayload = await passkeyRequest("/-/auth/passkey-register-finish-cmd", {
				challengeId: beginPayload.challengeId,
				credential: toJSONCredential(attestation),
				name: typeof passkeyName === "string" ? passkeyName.trim() : "",
			})

			if (dialogID) {
				const dialog = document.getElementById(dialogID)
				if (dialog && dialog.open) {
					dialog.close()
				}
			}

			try {
				if (typeof finishPayload.recoveryCodesToken !== "string" || finishPayload.recoveryCodesToken.length === 0) {
					throw new PasskeyError(passkeyMessage("backupCodesUnavailable"))
				}
				await window.simpledmsShowRecoveryCodes(finishPayload.recoveryCodesToken)
			} finally {
				// The update can lead to another page, which would close the backup codes.
				dispatchAccountUpdated()
			}
			window.simpledmsShowClientSnackbar(passkeyMessage("registered"))
		} catch (err) {
			throw new PasskeyError(passkeyErrorMessage(err, {
				alreadyRegistered: "alreadyRegistered",
				cancelled: "registrationCancelled",
				failed: "registrationFailed",
			}))
		}
	}

	document.body.addEventListener("passkeyRecoveryCodesGenerated", async function(e) {
		const detail = e && e.detail ? e.detail : {}
		const value = detail && typeof detail.value === "object" && detail.value !== null ? detail.value : detail
		const recoveryCodesToken = typeof value.recoveryCodesToken === "string" ? value.recoveryCodesToken : ""

		if (recoveryCodesToken.length === 0) {
			showPasskeyError(passkeyMessage("noBackupCodesReturned"))
			return
		}

		try {
			await window.simpledmsShowRecoveryCodes(recoveryCodesToken)
			window.simpledmsShowClientSnackbar(passkeyMessage("backupCodesRegenerated"))
		} catch (err) {
			showPasskeyError(passkeyErrorMessage(err, { failed: "couldNotRegenerateBackupCodes" }))
		}
	})
})()
