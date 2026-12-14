package media.watchmy.client.core.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import java.io.ByteArrayOutputStream
import java.math.BigInteger
import java.security.KeyFactory
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.interfaces.ECPublicKey
import java.security.interfaces.RSAPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.X509EncodedKeySpec
import java.util.Base64

/**
 * The restore key's public key in the form the servers take: Play services
 * gives a COSE key where a browser gives SubjectPublicKeyInfo, and the
 * server refused it (422) until the app turned it into the same key's
 * SubjectPublicKeyInfo.
 */
class RestoreKeyPublicKeyTest {
    @Test
    fun `a P-256 COSE key becomes the same key's SubjectPublicKeyInfo`() {
        val pair = CoseKeys.ecPair()
        val spki = RestoreKeyPublicKey.spki(CoseKeys.b64(CoseKeys.ec2(pair.public as ECPublicKey)))
        assertEquals(CoseKeys.b64(pair.public.encoded), spki)
        val back = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(Base64.getUrlDecoder().decode(spki)))
        assertEquals(pair.public, back)
    }

    @Test
    fun `an RSA COSE key becomes the same key's SubjectPublicKeyInfo`() {
        val pair = KeyPairGenerator.getInstance("RSA").apply { initialize(2048) }.generateKeyPair()
        val spki = RestoreKeyPublicKey.spki(CoseKeys.b64(CoseKeys.rsa(pair.public as RSAPublicKey)))
        assertEquals(CoseKeys.b64(pair.public.encoded), spki)
    }

    @Test
    fun `a key already in SubjectPublicKeyInfo is kept as it is`() {
        val spki = CoseKeys.b64(CoseKeys.ecPair().public.encoded)
        assertEquals(spki, RestoreKeyPublicKey.spki(spki))
    }

    @Test
    fun `a COSE key of another kind is refused`() {
        // kty 1 (OKP, Ed25519): the servers take it, but Play services hasn't been seen making one.
        val okp = CoseKeys.map(listOf(1L to 1L, 3L to -8L, -1L to 6L, -2L to ByteArray(32)))
        assertThrows(IllegalStateException::class.java) { RestoreKeyPublicKey.spki(CoseKeys.b64(okp)) }
    }
}

/** COSE keys as Play services writes them, for the tests. */
internal object CoseKeys {
    fun ecPair(): KeyPair = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()

    fun b64(bytes: ByteArray): String = Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)

    /** kty EC2, alg ES256, crv P-256, x, y. */
    fun ec2(key: ECPublicKey): ByteArray =
        map(listOf(1L to 2L, 3L to -7L, -1L to 1L, -2L to fixed(key.w.affineX, 32), -3L to fixed(key.w.affineY, 32)))

    /** kty RSA, alg RS256, n, e. */
    fun rsa(key: RSAPublicKey): ByteArray =
        map(listOf(1L to 3L, 3L to -257L, -1L to unsigned(key.modulus), -2L to unsigned(key.publicExponent)))

    fun map(entries: List<Pair<Long, Any>>): ByteArray {
        val out = ByteArrayOutputStream()
        head(out, 5, entries.size.toLong())
        for ((label, value) in entries) {
            int(out, label)
            when (value) {
                is Long -> int(out, value)
                is ByteArray -> {
                    head(out, 2, value.size.toLong())
                    out.write(value)
                }
                else -> error("unexpected $value")
            }
        }
        return out.toByteArray()
    }

    private fun int(out: ByteArrayOutputStream, v: Long) = if (v >= 0) head(out, 0, v) else head(out, 1, -1 - v)

    private fun head(out: ByteArrayOutputStream, major: Int, v: Long) {
        val m = major shl 5
        when {
            v < 24 -> out.write(m or v.toInt())
            v < 0x100 -> { out.write(m or 24); out.write(v.toInt()) }
            v < 0x10000 -> { out.write(m or 25); out.write((v shr 8).toInt()); out.write(v.toInt() and 0xff) }
            else -> { out.write(m or 26); for (s in 24 downTo 0 step 8) out.write(((v shr s) and 0xff).toInt()) }
        }
    }

    private fun fixed(n: BigInteger, size: Int): ByteArray {
        val raw = unsigned(n)
        return ByteArray(size - raw.size) + raw
    }

    private fun unsigned(n: BigInteger): ByteArray = n.toByteArray().let { if (it.size > 1 && it[0] == 0.toByte()) it.copyOfRange(1, it.size) else it }
}
