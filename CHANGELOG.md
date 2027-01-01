# Changelog

The [GitHub releases](https://github.com/simpledms/simpledms/releases) also have screenshots and a link to all commits of a release. Version 1.3.0 is the first one with release notes.

## Unreleased

### Fixed

- A valid SimpleDMS Business key now hides the "Powered by SimpleDMS" link on both the shared and organization sign-in pages.
- An empty session cookie or a session for a deleted account now takes you back to sign-in.
- Downloads now report an error if the file encryption key is unavailable. Previously, they could hang.
- Uploads now report a failed read even when storage rejects the upload at the same time.
- A failed storage check no longer deletes an existing copy or its previous versions. SimpleDMS verifies the temporary file before replacing a damaged copy.
- Older account uploads now keep their original checksums until the organization can read the new copy.
- A failed deletion in storage no longer blocks later files in the queue.
- SimpleDMS opens the intended database even if its folder name contains `#`, `?` or a sequence such as `%20`.

### Security

- Deleting an account now clears its old two-factor authentication secrets and pending passkey challenges.
- SimpleDMS asks browsers and proxies not to store pages and downloads that depend on the signed-in account.
- Development logs omit SQL parameter values. Error logs and service status checks no longer display the contents of a panic.
- Only the service account has access to newly created database files and data directories by default.

### Upgrade notes

- The Docker image is smaller because it no longer includes the APT package lists. No action is required.
- Existing permissions stay unchanged. Check access to the data directory, databases and journal files. Allow only the service account and authorized backup operators.
- If startup reports a database at an old path, stop SimpleDMS and back up both locations. Check which database holds your data before moving it and its journal files to the configured path.
- When SimpleDMS moves an older account upload into an organization, it needs temporary disk space for one copy of the stored file.

## 1.20.0 (2026-12-31)

### New

- **Single sign-on (SSO).** Sign in with your organization's OpenID Connect provider. Owners connect and test the provider in organization settings, then share the organization's sign-in page. Hosted plans Pro and Unlimited include SSO. Self-hosted installations need a SimpleDMS Business key for setup.
- **Automatic user creation.** Owners can choose which email domains qualify for automatic registration. When someone from one of those domains first signs in with SSO, SimpleDMS creates their account and emails the owners. Owners then assign the new user to Spaces.
- **New layout.** Navigation, lists, details and side sheets are separate rounded panes, in light and dark mode. The expanded menu shows the SimpleDMS name in bold beside the menu button. On phones, document previews fill the space below the toolbar. On touch screens, PDF pages fit the preview width. Selected items have a muted cyan color. The panes animate when they open and close, unless your device is set to reduce motion.
- **Permanent deletion.** Delete individual files permanently or use "Empty Trash" to free storage. Only a backup can restore these files and their versions. By default, anyone who can open a Space can permanently delete files in its Trash. Owners can turn it off for the whole organization with "Disable permanent deletion" in the settings.
- **Editing users and the organization.** Owners can change the name and role of a user in the user's menu, and rename the organization in the settings. A new role no longer means deleting the user and creating them again.
- **Keyboard use.** Files, Spaces, tables, menus, and the sort and view options can be reached with Tab and opened with Enter, so you can work without a mouse.
- **Scanners that reuse a file name.** If a device sends another scan over WebDAV under a name it has already used, the scan is saved with a number, such as `scan (2).pdf`. Before, it was refused until somebody had filed the earlier one, and only the scanner showed the error. If a device sends the same scan twice, it is saved once as long as the first one is in the Inbox.
- **French and Italian accounts.** Users can choose French or Italian under "Edit account", and owners when they create a user. The whole app and all emails then use that language. Before, only pages for signed-out visitors were available in French and Italian. Accounts that are created with SSO start in the language of the browser.
- **More MCP tools.** AI assistants can list the Trash and delete files in it permanently. They can also list transfer destinations, move an Inbox file to another Space, list file types and filter searches by file type, such as `.pdf`. Deleting and moving need a credential with write access.
- **Passkey recovery.** To help a user who lost their passkey, select "Create backup codes" in system settings as an admin or on your account page as a supporter. Issuing codes ends the user's active sessions.
- The menu of a file has a "Download" entry.
- The MCP credentials page shows the last use of each credential. The time updates at most once every 15 minutes.
- You get an email when your password, your passkeys or your backup codes change.

### Improved

- Document notes keep showing the names of authors and editors after you delete their accounts.
- The new SimpleDMS favicon adapts to light and dark mode.
- The file tables in Files and Inbox adapt to narrow windows and show the other values below the file name.
- Tab rows fade out toward hidden tabs, keep the active tab in view and can be dragged with the mouse.
- A search or filter without matches says so instead of calling the folder empty.
- Users without a Space read that an owner has to assign them to one.
- The app icon has rounded corners and adapts to the icon shape on Android.
- Files, Spaces and table rows open in a new tab with Ctrl-click or Cmd-click.
- Units appear next to field names in forms, filters, tables and lists.
- File sizes use KiB, MiB, GiB and TiB.
- Error messages have their own color, stay for 10 seconds, and also appear if the server cannot be reached.
- Messages about invalid input name the field and say what is wrong.
- Messages about a taken name, a name that is not allowed or an entry in use say so instead of "database constraint violation".
- Messages after too many attempts say how long to wait.
- Confirmations name the affected object and the consequence.
- The Trash shows who deleted a file, and the message after restoring names the folder and has a link to the file.
- The current version of a file is marked, and the dialogs for a new version say which name the file gets.
- The upload dialog shows the maximum file size, and the system settings show the upload limit.
- The details of a file say why it has no recognized text.
- Duplicates that are in the Inbox are marked and open there.
- The page for shared files lists them and says how long they are kept.
- SimpleDMS can be chosen to open Excel, PowerPoint, text, CSV and TIFF files.
- On the sign-in page, "Sign in with SSO", "Forgot password?" and "Use backup code" take over the email address you already entered.
- User lists show the role as text.
- Sign-in, Space, SSO, field and passphrase dialogs explain options that are easy to misunderstand.
- Password fields state the minimum length.
- The dialogs for registering and deleting a passkey name the passkey and say what happens to your backup codes and your password.
- Downloaded and printed backup codes contain the email address you need to use them. On phones, you can copy, download and print them too.
- "Forgot password?" tells accounts with a passkey how to sign in. Before, they got a temporary password that they could not use.
- WAV and OGG recordings play in the preview.
- If the browser cannot display a PDF, the preview says so and offers the download.
- The title of the browser tab names the current page.
- Outlined buttons and filter chips show when they have the keyboard focus.
- Dialogs that have nothing to choose from say so and link to the page where you can add it.
- Screen readers announce the names of icon buttons, dialogs and previews, and no longer announce forms as links.
- WebDAV errors state the reason.
- MCP tools describe units and limits, mark tools that change or delete data, and say why a file has no text.
- German, French and Italian texts were completed and corrected.

### Works differently

- Members must use SSO after their first SSO sign-in. Owners can still use a passkey or backup code, and a password if the organization allows it. SSO sessions end after 12 hours.
- On the hosted service, switching to a paid plan requires a billing address. Companies in the EU or EEA must also provide a VAT number.
- Everyone in an organization sees timestamps in the same time zone. In Settings, owners can change the country, choose a time zone or restore the country default. Pages outside an organization use UTC.
- Open filters or file details at the right end of the toolbar. When the panel is open, close it in its header. On smaller screens, use the filter or dialog icon and close the dialog with the X.
- Deleting a document type, field or tag group in use is now possible. After you confirm, it is removed from all files that use it. A field is deleted with its values and a tag group with its tags. MCP clients can still delete only unused ones.
- Menus offer only the actions that you may carry out, so some entries are missing for users who are not owners.
- The upload limit is changed with "Manage upload limit" on the "Maximum file size" card in the system settings.
- German texts say "anmelden" instead of "einloggen" and "Eigentümer" instead of "Besitzer". French texts use "vous".
- Two document types in a Space can no longer get the same name. Existing ones keep theirs.
- First and last names can have at most 50 characters, and the name of an organization at most 80. Longer names stay until you edit them.
- The Back button of the browser returns to the previous folder or closes the file you opened. Before, it left Files.
- The backup codes close only with the button, not with Escape or a click next to the dialog, because they are shown only once.
- Amounts can have at most two decimals, and dates need a year with four digits. Before, SimpleDMS rounded or changed such values without a message.
- The operating system no longer offers SimpleDMS to open JavaScript and WOFF files. You can still upload them.
- Registering or deleting a passkey and regenerating backup codes sign you out on your other devices, so that a stolen session does not stay signed in.
- Sensitive actions ask for your password in their dialog, or for your passkey if you sign in with one. These are adding or deleting a passkey, regenerating backup codes, clearing a temporary password, setting the first app passphrase, creating a WebDAV or MCP credential, creating a user, making a user an owner, resetting the SSO link of a user, and changing SSO or passkey enforcement for the organization. Setting a first password asks only if you signed in more than 15 minutes ago. If you signed in with SSO, there is no question, but you must have signed in within the last 15 minutes.
- If you lost your passkey, sign in with a backup code and register a new passkey with "Use a backup code instead" and another code.
- Owners who do not use SSO need a passkey themselves before they can turn on passkey enforcement.
- Turning on passkey enforcement signs out all members who do not use SSO. If an organization already enforces passkeys, members without one must register it before they can continue, also if they are still signed in.

### Fixed

- Sorting files by name now ignores capitalisation and places umlauts alongside their base letters.
- An expired session no longer looks like a successful save. The app says that the session has expired.
- Pages that fail to load show an error page instead of a blank one.
- Clearing a number or money field removes the value instead of saving 0.
- Filling in two date fields in a row saves both.
- A value you just typed is saved if you leave the field, the file or the page right away, and the next click counts.
- Amounts are saved as you typed them, with a dot or a comma. Before, 1.234 could become 1.23 and 12,50 could become 1250.
- Values that cannot be saved, such as incomplete dates, get a message that names the field.
- Field filters find files in subfolders.
- Changing a filter keeps the open file open.
- Filters on a deleted tag, field or document type no longer leave the list empty.
- Searching or filtering after you scrolled down no longer shows files twice. This also applies to the folders in the "Move" dialog.
- The title of an open file changes with its document type, tags and fields.
- Clicking a tag or a document type sets what you chose, also after a double click or if somebody else changed it in the meantime.
- A double click no longer creates an entry twice, and "Mark as done" no longer files the next document too.
- Names can no longer consist of spaces, and spaces at the start and the end are removed. Before, a list could show several entries with the same name.
- Two files in a folder can no longer have the same name if one comes from macOS and stores umlauts differently.
- The message about a name that is too long says that umlauts and emojis count more than once.
- Lists of users and Spaces are sorted regardless of capital letters and umlauts.
- File, folder and tag names are no longer translated, and names with "%" are shown correctly.
- The Fields and Versions tabs work in the Trash.
- Unzipping an archive no longer fails. If a file in the archive cannot be saved, a message says why, and no empty folders are left. Umlauts in archives from Windows are kept.
- A file uploaded to a folder that is deleted in the meantime is refused with a message. Before, the file was lost and searching the Space failed.
- If you close the upload dialog during an upload, you still get its result.
- "Move" on an Inbox file that is open in Files takes it out of the Inbox.
- If sharing files with the app fails, you see the reason instead of HTML source.
- The search finds the text of a new version, also if the text of the old one was still being recognized during the upload.
- The preview shows the umlauts of text files that are not stored as UTF-8.
- An older version is downloaded with its own name and file type.
- Your browser or WebDAV client reports a download that breaks off. Before, the incomplete file could be saved as if it were complete.
- Slow downloads no longer keep other users from loading pages, and unfinished requests no longer keep them from saving changes.
- Downloaded files keep spaces and umlauts in their names.
- Emails use the language of the recipient.
- Messages of actions that load a new page are shown, for example after signing in with a backup code. Messages also appear while the details of a file are open.
- Links to deleted files, folders and document types say that the item does not exist instead of "Something went wrong".
- Dialogs no longer appear in the language of another user who opens one at the same moment.
- The "Meeting notes" template keeps its "Participants" field.
- Escape closes a menu right after it was opened.
- The "Actions" menu of the last rows stays inside the window. Before, "Delete" could be out of reach in new versions of Chrome.
- The "Move" dialog shows its folders in low windows, such as on a phone in landscape.
- The first field of a page or dialog has the focus right away, and closing a dialog returns the focus to the button that opened it.
- Dialogs no longer jump back to the first field if you go to the next one right after they open.
- New organizations are set up in the order in which they registered.
- Filter chips wrap instead of being cut off.
- The root folder of a Space can no longer be deleted or renamed by a direct request. Deleting it made an empty Space unusable.
- An expired temporary password no longer prevents you from changing your password.
- The account page offers "Change password" and "Set password" when you need them.
- Signing in works from a tab that still shows the sign-in page after you signed in or out in another one.
- An unlock page that was opened before somebody unlocked the app continues to the app.
- Registering a second passkey on the same device is refused. Before, it made the first one unusable, although the list still showed it.
- Different users can use the same label for a WebDAV credential in a Space, and the label of a revoked credential can be used again.
- Inviting somebody who has an account in another organization says so instead of "An entry with this name already exists."
- If registering a passkey fails or you cancel it, the dialog stays open. A double click no longer starts the registration twice.
- If your organization requires a passkey, the backup codes stay open after you register it. Before, the next page replaced them at once.
- A database error no longer signs you out.
- Admins and supporters can create new backup codes for users of all organizations who lost their passkey. Before, it worked only in organizations they own. Accounts that cannot sign in with backup codes are refused.
- On a server that sends no emails, "Reset password" says so and keeps the temporary password, instead of confirming an email that never arrives.

### Security

- Sensitive actions require a password, a passkey or a recent SSO sign-in. This limits what someone can do with a stolen session.
- Owners receive an email when the SSO connection or enforcement changes. Owners with a passkey can require SSO for accounts the organization owns and keep their passkey for recovery.
- Passkey registration must finish in the session that started it.
- Rapid password retries no longer extend the ten-second delay for an email address to a minute. The separate limit for each network still applies.
- Members of a Space could request the names and email addresses of all users in the organization who are not in that Space. Now only owners can (GHSA-6vjq-rgq5-hw7m, reported by Cosmess).
- Imports from a URL could reach services on the SimpleDMS server itself. The addresses that made this possible are now blocked (GHSA-fh4c-m64j-mvvw).
- Wrong passwords, password resets and wrong backup codes no longer reveal through the message, the response time or the limit on attempts whether an email address has an account. Accounts that use a passkey or SSO still get the hint to use it.
- Limits on sign-in attempts count all addresses of an IPv6 network (/64) as one client. Before, a client could get around them by changing its address.
- Requests from a few addresses can no longer keep everybody else from signing in, or an operator from unlocking the app.
- Backup codes, the last step of a passkey sign-in and password changes have limits for each client or session.
- The minimum length of a password counts characters. Before, umlauts and emojis counted more than once, so shorter passwords were accepted.
- The app passphrase can no longer consist of spaces.
- Supporters can no longer create backup codes for the accounts of admins and other supporters.
- Go was updated to 1.27.5 and golang.org/x/net to 0.65.0, which fix known vulnerabilities.

### Breaking changes

- **WebDAV accepts repeated names.** Uploading or renaming a different file to a name the same credential already used in the Inbox now saves a numbered copy. Clients that expect HTTP 409 must handle success and check the saved name. The original path now refers to the latest upload. Use SimpleDMS to rename earlier scans.
- **WebDAV rate limits return HTTP 429.** After too many failed sign-ins with the same username from one client, wait for the interval in `Retry-After` before retrying. Clients that only handle HTTP 401 must also handle 429.
- **MCP reports used names as `conflict`.** This applies to `create_directory`, `upload_file`, the `filename` of `file_inbox_document` and the `new_directory_name` of `move_file` and `file_inbox_document`. Before, the code was `invalid_input`. `mark_inbox_file_done` returned `internal_error` and now also returns `conflict`. If your client checks for the old codes, adapt it.
- **MCP refuses document types with a used name.** `create_document_type` and `rename_document_type` return `invalid_input` if the Space already has a document type with that name. Before, they created a second one. Look for an existing type with `list_document_types` first.
- **MCP refuses to delete tags in a composed tag.** `delete_tag` returns `invalid_input` for them. Before, it deleted them and changed the composed tag without a warning. Remove the tag from the composed tag with `unassign_sub_tag` first.
- **Assisted passkey recovery requires identity confirmation.** Scripts that submit only the email address to `admin-passkey-recovery-cmd` will fail. Use "Create backup codes" or send the operator's password or passkey response in `IdentityConfirmation`. See the [passkey recovery guide](docs/passkey_operations.md#admin-assisted-recovery-runbook).

### Upgrade notes

- **Back up before upgrading.** Stop the service and take a consistent backup of the main database, all organization databases, object storage and configuration. Migrations run at startup. To return to 1.19.0, stop the service, restore the complete backup and start the previous version. The SSO migration cannot be reversed with the generated SQL. Changes made after the backup will be lost.
- The main database migrations add SSO, permanent deletion, the last use of MCP credentials and the organization associated with each email. They allow different users to reuse a WebDAV label. They also tie passkey registrations to sessions, so restart any registration that was in progress during the update.
- The migration of every organization database adds a list of files that still have to be removed from the storage.
- The server allows 20 seconds to read a request body for an ordinary page or form. The size limit is 1 MiB. File uploads use separate limits.
- If SimpleDMS serves HTTPS itself, it closes an HTTP/2 connection that accepts no data for ten minutes.
- Existing MCP credentials with write access can now permanently delete files in the Trash and transfer Inbox files to other Spaces. Review these credentials before upgrading and revoke any that should not have these permissions. Owners can disable permanent deletion for the organization.
- The main database migration adds the organization time zone. New and existing organizations default to the time zone of their country's capital or UTC if the country is unknown.
- For self-hosted SSO, set `SIMPLEDMS_PUBLIC_ORIGIN` and `SIMPLEDMS_LICENSE_KEY` for that origin and restart. The server must be able to reach the provider. After expiry, sign-in and client secret rotation still work. New connections and changes to the issuer or client ID require a valid key.
- Behind a reverse proxy, set `SIMPLEDMS_TRUSTED_PROXY_CIDRS` to the proxy networks and have the proxy overwrite `X-Forwarded-For` and `X-Forwarded-Proto`. Otherwise visitors may share a sign-in limit.
- SimpleDMS is now tested with Xberg 1.5.4 instead of 1.3.6. If you update your Xberg container, set `XBERG_ALLOW_UNAUTHENTICATED: "true"` for it, because SimpleDMS sends no token. Keep Xberg on a private network, because it then accepts requests from everyone who can reach it.
- Delete departing users in SimpleDMS as well as at the identity provider. Provider checks can take up to an hour, or up to 12 hours during an outage. For members who require SSO, MCP and WebDAV credentials pause seven days after the last SSO confirmation until the next SSO sign-in. Owners are exempt.
- The Docker image is based on Debian 13 (trixie) instead of Debian 12. You only have to act if you build your own image on top of it.
- Building from source requires Go 1.27.5 and the `sqlite_icu` build tag for filename sorting. The Docker image includes ICU.

## 1.19.0 (2026-12-03)

### New

- **Markdown extraction with Xberg.** SimpleDMS can send documents to [Xberg](https://github.com/xberg-io/xberg), which returns their content as Markdown and keeps the layout and the tables, also in scans. File info shows the Markdown next to the OCR text. AI assistants connected over MCP read it, so they can answer questions about tables in invoices, statements and reports. Tika stays the source for full-text search. Without Tika, the search uses the text from Xberg. Set `SIMPLEDMS_OCR_XBERG_URL` to enable it.
- **WebDAV read access.** WebDAV credentials can read the Inbox and Files. Before, they could only upload to the Inbox. Permissions are set per credential, so a scanner can stay upload-only while a file manager browses and opens documents.
- **Moving documents between Inboxes.** Hand a document to the Inbox of another Space, with an optional message. Its versions and notes move with it. Its document type, tags and fields are cleared, because they belong to the source Space. Owners can let a Space receive documents from members who cannot open it, for example for a shared accounting Inbox.
- **New navigation and organization page.** The navigation rail is organized by section and has a selector to switch between the organization and its Spaces. Each organization starts on its own page, which lists its Spaces and helps owners create the first one with suggested names.
- SimpleDMS sends an email when a user is added, an MCP or WebDAV credential is created, or a backup code is used to sign in.
- System administrators can enable a profiling endpoint with `SIMPLEDMS_PPROF_PATH`.

### Improved

- Organizations with many Spaces load faster.
- File listings load faster, and filters stay open while you navigate.
- The scheduler causes less load, because it only polls organizations with due work.
- The file list stays beside an opened file whenever there is room for both, also on tablets.
- The System status page checks more of the setup, and its badge also shows warnings.
- Menus, tooltips and wording are more consistent, and there are new PNG favicons.

### Works differently

- Existing WebDAV credentials can still only upload. Read access is a permission of the credential.
- Members without access to a Space cannot send documents to its Inbox until an owner turns this on for the Space.
- With Tika and Xberg both configured, every document is extracted twice.
- Environment variables are stored on the first start. Existing instances need `SIMPLEDMS_OVERRIDE_DB_CONFIG=true` to apply `SIMPLEDMS_OCR_XBERG_URL` and `SIMPLEDMS_PPROF_PATH`.
- Xberg downloads about 230 MB of models on first use and needs internet access for it. Pin the image and give it a persistent volume for the models.

### Fixed

- Files shared from the phone to the installed app reach the Inbox instead of the sign-in page.
- Saving a dialog right after it opened no longer loses the input or puts the text into the URL.
- File titles no longer collapse when the navigation rail and the Details sheet are both open.
- Pages with many elements load faster.
- Keyboard tooltips no longer disappear when focus returns to the page or scrolls a control into view.
- Deleting or editing a Space that no longer exists shows "Space not found." instead of an error.
- The passkey setup dialogs, the maintenance screen and the file types that the installed app opens were fixed.

### Security

- Uploaded files are served sandboxed, so HTML and SVG files cannot run scripts in the app.
- Session tokens are stored hashed.
- Changing or setting a password signs out the other sessions of the account.
- A temporary password can no longer replace an existing password.
- A WebDAV credential stops working when its owner is removed from the Space.
- Only owners can open the user list and the settings of an organization.
- Behind a trusted proxy, rate limits apply per client instead of to the address of the proxy.
- After repeated failed WebDAV sign-ins from one client, unknown usernames are refused without the expensive password check.
- HTTP servers limit header and idle time.
- All pages send noindex, frame protection and nosniff headers, and asset directories are no longer listed.
- URL imports block more private address ranges, and IPv6 ranges that embed IPv4 addresses.
- klauspost/compress was updated to 1.20.5 (GO-2026-6865).

### Breaking changes

- **Every user is signed out once.** Session tokens are now stored hashed, so users must sign in again after the upgrade.
- **S3 storage is required.** The server does not start without an S3 endpoint and a bucket that it can check or create. Configure both before the upgrade.
- **HTTPS is required.** Session cookies are `SameSite=None; Secure`, so the app must be served over HTTPS. Behind a reverse proxy, set `SIMPLEDMS_PUBLIC_ORIGIN` and `SIMPLEDMS_TRUSTED_PROXY_CIDRS`.
- **New organizations have no default Space.** Owners create the first Space on the organization page.
- **Absolute `-meta` paths are used as given.** Earlier versions stored the data of an absolute path inside the working directory, for example in `/srv/data/simpledms` for `-meta /data/simpledms` in Docker. If the data is still there, the server refuses to start and names both paths. Move the data or pass the old path. Relative paths, including the default, are unchanged. In Docker, an absolute path outside `/srv` is outside the volume.
- **Database migrations check existing data.** They run on startup. An organization with rows that break the new rules for attributes and field assignments stays in maintenance mode until the rows are fixed. Check the tenant databases before the upgrade.

## 1.18.1 (2026-11-03)

### Security

- This release warns of [CVE-2026-98432](https://www.cve.org/CVERecord?id=CVE-2026-98432), a critical vulnerability in the Linux kernel. SimpleDMS itself is unchanged. If you run it in Docker, update the kernel of the host system, because the container uses it.
- The Docker images were rebuilt with the latest Debian version as a precaution.

## 1.18.0 (2026-10-01)

### New

- **MCP server.** AI agents can use SimpleDMS directly. They can analyse your documents and suggest document types, tags and fields, or process the documents in your Inbox and assign metadata to them. See the [use cases](https://simpledms.eu/en/product/features/mcp), the [setup guide](https://simpledms.eu/en/resources/documentation/set-up-mcp) and the [tool reference](https://simpledms.eu/en/resources/technical-documentation/mcp).

## 1.17.0 (2026-09-28)

### New

- **OpenCloud integration.** Export files in OpenCloud and import them in SimpleDMS with the [OpenCloud integration](https://github.com/simpledms/opencloud-integration). See the guides for [users](https://simpledms.eu/en/resources/documentation/opencloud-integration) and [administrators](https://simpledms.eu/en/resources/technical-documentation/opencloud-integration).

## 1.16.0 (2026-09-08)

### New

- **Notes on documents.** Add several notes to a document and use them for short conversations with your co-workers.
- Self-hosters can unlock the app in the browser by opening it with `?unlock`, for example `https://simpledms.example.com?unlock`.

### Improved

- Smaller improvements to the user interface and bug fixes.

## 1.15.1 (2026-09-02)

### Improved

- The length of a WebDAV secret and the use of special characters can be chosen, for devices that do not accept long passwords.

### Fixed

- WebDAV uploads work behind a reverse proxy. Set the addresses of trusted proxies with `SIMPLEDMS_TRUSTED_PROXY_CIDRS`. Details are in [issue 49](https://github.com/simpledms/simpledms/issues/49).

## 1.15.0 (2026-08-28)

### New

- **WebDAV upload to the Inbox.** Scanners, multifunction printers and other applications can upload documents to your Inbox over WebDAV. See the [setup guide](https://simpledms.eu/en/resources/documentation/set-up-webdav).

### Improved

- File handling on upload was improved.

## 1.14.0 (2026-08-19)

### New

- **PDF preview for more file types.** Office, Markdown and HTML files can be viewed as PDF. [Gotenberg](https://github.com/gotenberg/gotenberg) converts them. Add it to the Docker Compose file and set `SIMPLEDMS_GOTENBERG_URL`, as described in the [setup guide](https://simpledms.eu/en/resources/technical-documentation/how-to-setup-simpledms-locally-with-docker-compose). Existing documents are converted on the next start.

### Fixed

- Smaller bug fixes.

## 1.13.3 (2026-08-03)

### Improved

- The active Space is selected in a combo box, which is quicker.

### Fixed

- Smaller bug fixes.

## 1.13.2 (2026-06-21)

### Fixed

- The database no longer causes a deadlock if only one CPU thread is available.

### Security

- Security improvements.

## 1.13.1 (2026-06-12)

### Improved

- Full-text search in the default filter mode is instant, even with more than one million documents in a Space.
- Ranked full-text search takes about 500 ms in a Space with one million documents.

## 1.13.0 (2026-06-12)

### Improved

- Full-text search is much faster.

### Works differently

- Full-text search acts as a filter by default and keeps the selected sort order. Sorting by rank is available as an option.

## 1.12.2 (2026-06-02)

### Improved

- Minor performance improvements.

## 1.12.1 (2026-05-31)

### Improved

- The navigation introduced in 1.12.0 was fine-tuned.

## 1.12.0 (2026-05-31)

### New

- **New navigation.** The app has the navigation rail of Material 3 Expressive.

### Improved

- Smaller improvements and bug fixes.

## 1.11.0 (2026-05-12)

### New

- **Table views.** The Inbox and Files can be shown as a [table](https://simpledms.eu/en/product/features/document-views).

### Improved

- Smaller improvements and bug fixes.

### Works differently

- The dashboard was cleaned up and split into several pages.

## 1.10.0 (2026-04-29)

### New

- **Duplicate detection.** The Inbox shows [duplicates](https://simpledms.eu/en/product/features/duplicate-detection) of a file, so you don't file it several times. This also works in Files and across Spaces.
- Documents in Files can be sorted by date.

### Improved

- Smaller improvements and bug fixes.

## 1.9.0 (2026-03-19)

### New

- **Passkeys.** Users can sign in with a passkey, which is more secure than a password.
- **Upload from URLs.** A new page uploads files from URLs. The [Nextcloud integration](https://github.com/simpledms/nextcloud-integration) uses it to send files from Nextcloud to SimpleDMS.
- System administrators can limit the file size of uploads.

### Improved

- Smaller improvements and bug fixes.

## 1.8.0 (2026-02-20)

### New

- First version of a plugin system with hooks.

### Improved

- A Space can hold one million files, and concurrent uploads are much faster.
- The design was streamlined and the app is easier to use.

### Works differently

- The license no longer requires a "powered by" button on the login page if the main menu is shown there, which is the new default.

### Fixed

- Many bug fixes.

## 1.7.0 (2026-02-05)

### New

- **Built-in document types.** Import ready-made document types to start using the app sooner. You can change them to fit your needs after the import.

### Improved

- Smaller improvements and bug fixes.

## 1.6.0 (2026-02-02)

### New

- **Versioning.** Add a new version of a document by uploading it in the "Versions" tab or by selecting a file from the Inbox.

### Improved

- Translations were completed.

### Fixed

- Small bug fixes.

### Breaking changes

- **An organization can be stuck in maintenance mode.** This happens if an earlier database migration failed, and shows as errors when you select a Space. If `docker compose logs` warns about a tenant in maintenance mode, set `maintenance_mode_enabled_at` to `NULL` for it in the `tenants` table of `main.sqlite3` and restart the app. In most cases the failed migration was rolled back and the database is clean.

## 1.5.1 (2026-01-31)

### Fixed

- Spaces can be renamed when there are several of them.

## 1.5.0 (2026-01-30)

### New

- **Standalone fields.** Fields can be added to a file without a document type. Before, a field was always part of a document type.

### Fixed

- Smaller bug fixes.

## 1.4.1 (2026-01-29)

### Improved

- Smaller improvements and bug fixes.

## 1.4.0 (2026-01-27)

### New

- **Trash.** Deleted files can be viewed and restored in the Trash. Before, they were kept but could not be reached. A restored file returns to its folder, or to the Inbox if the folder no longer exists.
- Files in the Inbox have a download button.
- Date fields suggest the dates found in the content of a file.
- Files can be filtered by a date range with "between".
- `SIMPLEDMS_OVERRIDE_DB_CONFIG` replaces the configuration in the database with the values of the environment variables. Before, most variables were read only on initialization.

### Improved

- The Inbox shows when text recognition is not finished yet.
- Smaller improvements and many bug fixes.

## 1.3.0 (2026-01-20)

### New

- **Metadata suggestions.** SimpleDMS suggests document types and tags for a file, so you process files faster.

### Improved

- Smaller improvements and bug fixes.

### Works differently

- The additional license terms were relaxed to align better with the AGPL.
