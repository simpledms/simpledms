package i18n

import (
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// gotext helper for SaaS-specific form labels.
//
//nolint:unused // gotext discovers these translation labels without a runtime call.
func saasFormFieldsGotextHelper() {
	pp := message.NewPrinter(language.English)
	pp.Sprintf("Sign up")
	pp.Sprintf("Sign up [subject]")
	pp.Sprintf("Free 30-day trial, no credit card required.")
	pp.Sprintf("Organization name")
	pp.Sprintf("Personal")
	// BillingAddressData lives in the tenant model, outside the action form extractor.
	pp.Sprintf("Street")
	pp.Sprintf("House number")
	pp.Sprintf("Additional address info")
	pp.Sprintf("Postal code")
	pp.Sprintf("City")
	pp.Sprintf("Accept terms of service")
	pp.Sprintf("Accept privacy policy")
	pp.Sprintf("Registration successful, please check your emails for your password.")
	pp.Sprintf("Please accept the terms of service and privacy policy.")
	pp.Sprintf("For registrations outside Switzerland, please provide an organization name. Individuals can only register from Switzerland.")
	pp.Sprintf("Too many registration attempts. Please try again in an hour.")
	pp.Sprintf("Sign up is disabled.")
	pp.Sprintf("Sign up is temporarily unavailable.")
	pp.Sprintf("Organization deleted.")
}

// gotext helper for the other texts of the SaaS module, which is not part of this repository.
//
//nolint:unused // gotext discovers these texts without a runtime call.
func saasTextsGotextHelper() {
	var (
		count, requests, version                 int
		date, duration, id, name, size, textPart string
	)
	pp := message.NewPrinter(language.English)
	pp.Sprintf("%s (%d)", name, count)
	pp.Sprintf("%s, deleted on %s", textPart, date)
	pp.Sprintf("A backup, file check or permanent deletion of this organization is in progress. Please try again later.")
	pp.Sprintf("Actual size %s", size)
	pp.Sprintf("All organizations")
	pp.Sprintf("An owner must remove the SSO connection before you can switch this organization to Trial.")
	pp.Sprintf("An organization can only be deleted permanently 30 days after it was deleted.")
	pp.Sprintf("An account with email %s already exists.", textPart)
	pp.Sprintf("Automatic recovery requires a temporary object in this organization's storage.")
	pp.Sprintf("Back to organizations")
	pp.Sprintf("Backup account email is missing.")
	pp.Sprintf("Backup blob does not match its stored file.")
	pp.Sprintf("Backup blob not found for stored file.")
	pp.Sprintf("Backup contains an invalid entry.")
	pp.Sprintf("Backup contains an invalid storage filename.")
	pp.Sprintf("Backup contains duplicate entries.")
	pp.Sprintf("Backup entry %s is invalid.", name)
	pp.Sprintf("Backup entry %s is missing.", name)
	pp.Sprintf("Backup entry %s is too large.", name)
	pp.Sprintf("Backup file")
	pp.Sprintf("Backup file is empty.")
	pp.Sprintf("Backup has too many entries.")
	pp.Sprintf("Backup is not a valid ZIP archive.")
	pp.Sprintf("Backup is too large. Maximum allowed size is %s.", size)
	pp.Sprintf("Backup restored as organization «%s».", name)
	pp.Sprintf("Backup user email is missing.")
	pp.Sprintf("Can be deleted permanently from: %s", date)
	pp.Sprintf("Changing plans is disabled.")
	pp.Sprintf("Check files")
	pp.Sprintf("Check your emails")
	pp.Sprintf(
		"Checked %d stored files with %d list requests in %s. Object contents are not verified.",
		count, requests, duration,
	)
	pp.Sprintf("Create organization")
	pp.Sprintf("Delete permanently")
	pp.Sprintf(
		"Delete the organization «%s»? All accounts owned by it will be deleted globally.",
		name,
	)
	pp.Sprintf(
		"Delete «%s» permanently, with all its versions, notes, tags, and fields? This cannot be undone.",
		name,
	)
	pp.Sprintf("Deleted Space «%s»", name)
	pp.Sprintf("Deleted: %s", date)
	pp.Sprintf("Deleting organizations is disabled.")
	pp.Sprintf("Document deleted permanently.")
	pp.Sprintf("Edit upload limit")
	pp.Sprintf("Expanded backup is too large.")
	pp.Sprintf("Expected size %s", size)
	pp.Sprintf("File check")
	pp.Sprintf("File check: %s", name)
	pp.Sprintf("File recovered from its temporary object.")
	pp.Sprintf("Files: %s", textPart)
	pp.Sprintf("Filter organizations")
	pp.Sprintf("Important")
	pp.Sprintf("Initial user email: %s", textPart)
	pp.Sprintf("Initialized: %s", textPart)
	pp.Sprintf("Maintenance mode: %s", textPart)
	pp.Sprintf("Invalid page range.")
	pp.Sprintf("Missing in storage")
	pp.Sprintf("Most files first")
	pp.Sprintf("Most storage used first")
	pp.Sprintf("No account context available.")
	pp.Sprintf("No checksum or original upload size is recorded. The storage size was not corrected.")
	pp.Sprintf("No content or storage hash was recorded for this file. Its uploaded content cannot be verified automatically.")
	pp.Sprintf("No issues found.")
	pp.Sprintf("No organizations found.")
	pp.Sprintf("No temporary object")
	pp.Sprintf("Not a document version, for example a preview")
	pp.Sprintf("Not moved to final destination")
	pp.Sprintf("Object %s", name)
	pp.Sprintf("Only documents in the Trash can be deleted permanently.")
	pp.Sprintf("Only restore backups from trustworthy sources. Backup files, especially the database, can be corrupted or malicious. Users from this backup must not already exist in this system. Restore fails if an account with the same email already exists.")
	pp.Sprintf("Organization ID is required.")
	pp.Sprintf("Organization backup restore is disabled.")
	pp.Sprintf("Organization backups are disabled.")
	pp.Sprintf("Organization created. The owner receives the password by email.")
	pp.Sprintf("Organization deleted permanently.")
	pp.Sprintf("Organization is not initialized yet.")
	pp.Sprintf("Organizations")
	pp.Sprintf("Organizations (%d)", count)
	pp.Sprintf("Permanent deletion has already started.")
	pp.Sprintf(
		"Permanently delete the organization «%s» with all its files and accounts? This cannot be undone.",
		name,
	)
	pp.Sprintf("Plan changed to «%s».", name)
	pp.Sprintf("Plan: %s", textPart)
	pp.Sprintf("Please open this page from SimpleDMS.")
	pp.Sprintf("Please select a backup ZIP file.")
	pp.Sprintf("Recorded storage size corrected.")
	pp.Sprintf("Recover from temporary object")
	pp.Sprintf("Restore backup")
	pp.Sprintf("Size differs from upload")
	pp.Sprintf("Sort organizations")
	pp.Sprintf("Space «%s»", name)
	pp.Sprintf("Spaces: %s", textPart)
	pp.Sprintf("Storage quota: %s", size)
	pp.Sprintf("Storage used: %s", size)
	pp.Sprintf("Stored file %s", id)
	pp.Sprintf("Stored file not found.")
	pp.Sprintf("Stored outside of organization storage")
	pp.Sprintf("Temporary object exists")
	pp.Sprintf(
		"The backup cannot be created because files are missing or damaged in the storage (%d). Please contact support.",
		count,
	)
	pp.Sprintf("The content of these files is not available anymore. Downloads and backups fail.")
	pp.Sprintf("The file belongs to a different storage location.")
	pp.Sprintf("The file content does not match the recorded content hash. The file was not repaired.")
	pp.Sprintf("The issue does not exist anymore. Reload the page to see the current state.")
	pp.Sprintf("The database of this organization cannot be read. If it cannot be repaired, remove its file and try again.")
	pp.Sprintf("The database of this organization is missing or damaged.")
	pp.Sprintf("The object could not be verified. The size was not corrected.")
	pp.Sprintf("The object does not match the recorded storage hash, and no content hash is available. The file was not repaired.")
	pp.Sprintf(
		"The object's decompressed size is %d bytes, but the recorded upload size is %d bytes. The file was not repaired.",
		count, requests,
	)
	pp.Sprintf(
		"The database of the organization «%s» (%s) cannot be read. It may still need files in the storage of this organization.",
		name, id,
	)
	pp.Sprintf(
		"The organization «%s» (%s) still needs files in the storage of this organization. See its file check.",
		name, id,
	)
	pp.Sprintf("The stored file changed. Reload the page and try again.")
	pp.Sprintf("The temporary object could not be verified. The file was not recovered.")
	pp.Sprintf("The temporary object does not exist anymore.")
	pp.Sprintf("These files are stored in the storage of another organization, for example after a restore with an older version. As long as they are there, the other organization cannot be deleted permanently.")
	pp.Sprintf("These files were truncated or replaced in storage, or their recorded size is wrong. Recorded hashes must match. For legacy files without hashes, only the storage size can be corrected after fully decoding the file and checking its original size.")
	pp.Sprintf("These uploads succeeded more than an hour ago, but were not moved to their final destination. Without a temporary object, downloads and backups fail.")
	pp.Sprintf("Unnamed organization")
	pp.Sprintf("Unsupported backup format version.")
	pp.Sprintf("Upload limit: %s", size)
	pp.Sprintf("Users: %s", textPart)
	pp.Sprintf("Verify content and correct size")
	pp.Sprintf("Version %d of «%s»", version, name)
	pp.Sprintf("We sent you an email with a temporary password. Use it to sign in with your email address.")
	pp.Sprintf("With user logins")
	pp.Sprintf("Yes (%s)", date)
	pp.Sprintf("You are already downloading a backup of this organization.")
	pp.Sprintf("You are not allowed to delete this organization.")
	pp.Sprintf("You are not allowed to download this organization backup.")
	pp.Sprintf("You must be an admin to change plans.")
	pp.Sprintf("You must be an admin to check files.")
	pp.Sprintf("You must be an admin to manage organizations.")
	pp.Sprintf("You must be an admin to repair files.")
	pp.Sprintf("You must be an admin to restore organization backups.")
	pp.Sprintf("You must be signed in to change plans.")
	pp.Sprintf("ZIP file, at most 512 MiB")
}
