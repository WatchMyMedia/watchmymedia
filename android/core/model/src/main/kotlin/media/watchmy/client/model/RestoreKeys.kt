package media.watchmy.client.model

// Restore keys. On a phone or tablet the app enrols one key of its own, kept by
// Android's Credential Manager, with each server it signs in to; Android
// carries the key to a new phone with the rest of a backup or a phone-to-phone
// transfer, and the app there signs in again with it, without the password.
// The data layer does it all: nothing here is shown.

/**
 * The level that brought restore keys: enrolment with a device's sign-in,
 * and a sign-in with the key on a new phone, while the server's admin switch
 * (`ServerInfo.restoreKeys`) is on.
 */
const val RESTORE_KEYS_API_LEVEL = 46
