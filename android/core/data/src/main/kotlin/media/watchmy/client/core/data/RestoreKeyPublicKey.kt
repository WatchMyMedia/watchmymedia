package media.watchmy.client.core.data

import java.math.BigInteger
import java.security.AlgorithmParameters
import java.security.KeyFactory
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECParameterSpec
import java.security.spec.ECPoint
import java.security.spec.ECPublicKeySpec
import java.security.spec.RSAPublicKeySpec
import java.util.Base64

/**
 * The restore key's public key as the servers take it: SubjectPublicKeyInfo,
 * DER, base64url, as a browser's `response.publicKey` is. Google Play
 * services' reply to making a restore key gives a COSE key there instead
 * (a CBOR map; seen on an Android 15 emulator, December 2026), which this
 * turns into the same key's SubjectPublicKeyInfo. A reply already in that
 * form is kept as it is.
 */
internal object RestoreKeyPublicKey {
    fun spki(publicKey: String): String {
        val bytes = Base64.getUrlDecoder().decode(publicKey.trimEnd('='))
        // DER starts with a SEQUENCE; a COSE key is a CBOR map (major type 5).
        if (bytes.isNotEmpty() && bytes[0] == 0x30.toByte()) return publicKey
        val key = Cbor(bytes).map()
        val encoded = when (key[KTY]) {
            KTY_EC2 -> {
                if (key[CRV] != CRV_P256) error("a restore key on a curve other than P-256")
                val params = AlgorithmParameters.getInstance("EC").apply { init(ECGenParameterSpec("secp256r1")) }
                    .getParameterSpec(ECParameterSpec::class.java)
                val point = ECPoint(BigInteger(1, key.bytes(EC_X)), BigInteger(1, key.bytes(EC_Y)))
                KeyFactory.getInstance("EC").generatePublic(ECPublicKeySpec(point, params)).encoded
            }
            KTY_RSA -> KeyFactory.getInstance("RSA")
                .generatePublic(RSAPublicKeySpec(BigInteger(1, key.bytes(RSA_N)), BigInteger(1, key.bytes(RSA_E)))).encoded
            else -> error("a restore key of a type the servers don't take")
        }
        return Base64.getUrlEncoder().withoutPadding().encodeToString(encoded)
    }

    private fun Map<Long, Any>.bytes(label: Long) = this[label] as? ByteArray ?: error("a COSE key without its part $label")

    // COSE key labels and values (RFC 9053).
    private const val KTY = 1L
    private const val KTY_EC2 = 2L
    private const val KTY_RSA = 3L
    private const val CRV = -1L
    private const val CRV_P256 = 1L
    private const val EC_X = -2L
    private const val EC_Y = -3L
    private const val RSA_N = -1L
    private const val RSA_E = -2L

    /** The little of CBOR a COSE key uses: a map of integer labels to integers and byte strings. */
    private class Cbor(private val data: ByteArray) {
        private var at = 0

        fun map(): Map<Long, Any> {
            val (major, count) = head()
            if (major != 5) error("a COSE key that isn't a map")
            return (0 until count).associate { (item() as? Long ?: error("a COSE label that isn't a number")) to item() }
        }

        private fun item(): Any {
            val (major, value) = head()
            return when (major) {
                0 -> value
                1 -> -1 - value
                2 -> data.copyOfRange(at, at + value.toInt()).also { at += value.toInt() }
                else -> error("a COSE key with a CBOR item of type $major")
            }
        }

        private fun head(): Pair<Int, Long> {
            val first = data[at++].toInt() and 0xff
            val info = first and 0x1f
            val value = when {
                info < 24 -> info.toLong()
                info <= 27 -> {
                    val size = 1 shl (info - 24)
                    var v = 0L
                    repeat(size) { v = (v shl 8) or (data[at++].toLong() and 0xff) }
                    v
                }
                else -> error("a COSE key with CBOR this doesn't read")
            }
            return (first ushr 5) to value
        }
    }
}
