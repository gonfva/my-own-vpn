package com.github.gonfva.myownvpn.storage

import android.content.Context
import android.util.Base64
import com.google.crypto.tink.Aead
import com.google.crypto.tink.KeyTemplates
import com.google.crypto.tink.RegistryConfiguration
import com.google.crypto.tink.aead.AeadConfig
import com.google.crypto.tink.integration.android.AndroidKeysetManager
import mobile.CredentialStore

/**
 * Android Keystore-backed implementation of [mobile.CredentialStore] using
 * Google Tink AEAD (AES-256-GCM) encrypted in private SharedPreferences.
 *
 * Credentials are never logged or stored in plaintext.
 */
class AndroidCredentialStore(context: Context) : CredentialStore {

    private val appContext = context.applicationContext
    private val prefs = appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    private val aead: Aead

    init {
        AeadConfig.register()
        val keysetHandle = AndroidKeysetManager.Builder()
            .withSharedPref(appContext, KEYSET_NAME, KEYSET_PREFS_NAME)
            .withKeyTemplate(KeyTemplates.get("AES256_GCM"))
            .withMasterKeyUri(MASTER_KEY_URI)
            .build()
            .keysetHandle
        aead = keysetHandle.getPrimitive(RegistryConfiguration.get(), Aead::class.java)
    }

    override fun saveAWS(accessKeyID: String, secretAccessKey: String) {
        prefs.edit()
            .putString(KEY_AWS_ACCESS_KEY_ID, encrypt(accessKeyID, KEY_AWS_ACCESS_KEY_ID))
            .putString(KEY_AWS_SECRET_KEY, encrypt(secretAccessKey, KEY_AWS_SECRET_KEY))
            .apply()
    }

    override fun loadAWSAccessKeyID(): String {
        return decrypt(prefs.getString(KEY_AWS_ACCESS_KEY_ID, null), KEY_AWS_ACCESS_KEY_ID)
    }

    override fun loadAWSSecretAccessKey(): String {
        return decrypt(prefs.getString(KEY_AWS_SECRET_KEY, null), KEY_AWS_SECRET_KEY)
    }

    override fun deleteAWS() {
        prefs.edit()
            .remove(KEY_AWS_ACCESS_KEY_ID)
            .remove(KEY_AWS_SECRET_KEY)
            .apply()
    }

    override fun saveHetzner(apiToken: String) {
        prefs.edit()
            .putString(KEY_HETZNER_TOKEN, encrypt(apiToken, KEY_HETZNER_TOKEN))
            .apply()
    }

    override fun loadHetzner(): String {
        return decrypt(prefs.getString(KEY_HETZNER_TOKEN, null), KEY_HETZNER_TOKEN)
    }

    override fun deleteHetzner() {
        prefs.edit()
            .remove(KEY_HETZNER_TOKEN)
            .apply()
    }

    override fun hasCredentials(provider: String): Boolean {
        return when (provider.lowercase().trim()) {
            "aws" -> prefs.contains(KEY_AWS_ACCESS_KEY_ID) && prefs.contains(KEY_AWS_SECRET_KEY)
            "hetzner" -> prefs.contains(KEY_HETZNER_TOKEN)
            else -> false
        }
    }

    private fun encrypt(plaintext: String, associatedData: String): String {
        val ciphertext = aead.encrypt(
            plaintext.toByteArray(Charsets.UTF_8),
            associatedData.toByteArray(Charsets.UTF_8)
        )
        return Base64.encodeToString(ciphertext, Base64.NO_WRAP)
    }

    private fun decrypt(encoded: String?, associatedData: String): String {
        if (encoded.isNullOrEmpty()) return ""
        val ciphertext = Base64.decode(encoded, Base64.NO_WRAP)
        val plaintext = aead.decrypt(ciphertext, associatedData.toByteArray(Charsets.UTF_8))
        return String(plaintext, Charsets.UTF_8)
    }

    companion object {
        private const val PREFS_NAME = "my_own_vpn_encrypted_creds"
        private const val KEYSET_PREFS_NAME = "my_own_vpn_tink_keyset_prefs"
        private const val KEYSET_NAME = "my_own_vpn_aead_keyset"
        private const val MASTER_KEY_URI = "android-keystore://my_own_vpn_master_key"

        private const val KEY_AWS_ACCESS_KEY_ID = "aws_access_key_id"
        private const val KEY_AWS_SECRET_KEY = "aws_secret_access_key"
        private const val KEY_HETZNER_TOKEN = "hetzner_api_token"
    }
}
