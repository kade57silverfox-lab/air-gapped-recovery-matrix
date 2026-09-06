"""
Python-side test suite for validate_backup.py — proves the Python
implementation of the sealed-vault format agrees with the Go
implementation (internal/crypto/vault.go) on all the same edge cases
covered by tests/crypto_test.go.

Run with: python3 -m pytest scripts/tests -v
"""
import base64
import json
import struct
import sys
from pathlib import Path

import pytest
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

sys.path.insert(0, str(Path(__file__).parent.parent))
import validate_backup as vb  # noqa: E402


def make_vault(aes_key: bytes, sign_priv: Ed25519PrivateKey, plaintext: bytes, aad: bytes = b"") -> bytes:
    """Builds a vault in the same wire format as internal/crypto/vault.go,
    independent of validate_backup.py's own parser, so the test doesn't
    just check the module against itself."""
    import os
    import hashlib

    nonce = os.urandom(12)
    aesgcm = AESGCM(aes_key)
    ciphertext = aesgcm.encrypt(nonce, plaintext, aad or None)

    envelope = b"ARM1" + bytes([1]) + nonce + struct.pack(">I", len(ciphertext)) + ciphertext
    digest = hashlib.sha256(envelope).digest()
    sig = sign_priv.sign(digest)
    return envelope + struct.pack(">H", len(sig)) + sig


@pytest.fixture
def keypair(tmp_path):
    aes_key = b"\x11" * 32
    priv = Ed25519PrivateKey.generate()
    pub = priv.public_key()

    key_file = {
        "aes_key_b64": base64.b64encode(aes_key).decode(),
        "sign_pub_b64": base64.b64encode(
            pub.public_bytes_raw() if hasattr(pub, "public_bytes_raw") else pub.public_bytes(
                encoding=__import__("cryptography.hazmat.primitives.serialization", fromlist=["Encoding"]).Encoding.Raw,
                format=__import__("cryptography.hazmat.primitives.serialization", fromlist=["PublicFormat"]).PublicFormat.Raw,
            )
        ).decode(),
    }
    key_path = tmp_path / "site.key"
    key_path.write_text(json.dumps(key_file))
    return aes_key, priv, key_path


def test_round_trip(tmp_path, keypair):
    aes_key, priv, key_path = keypair
    plaintext = b'{"hostname":"wh-a-07"}'
    vault_bytes = make_vault(aes_key, priv, plaintext)
    vault_path = tmp_path / "backup.tar.vault"
    vault_path.write_bytes(vault_bytes)

    key = vb.load_site_key(key_path)
    result = vb.validate(vault_path, key)
    assert result.valid
    assert result.plaintext_bytes == len(plaintext)


def test_tampered_ciphertext_rejected(tmp_path, keypair):
    aes_key, priv, key_path = keypair
    vault_bytes = bytearray(make_vault(aes_key, priv, b"sensitive contents"))
    vault_bytes[len(vault_bytes) // 2] ^= 0xFF
    vault_path = tmp_path / "tampered.vault"
    vault_path.write_bytes(bytes(vault_bytes))

    key = vb.load_site_key(key_path)
    result = vb.validate(vault_path, key)
    assert not result.valid


def test_malformed_vault_rejected(tmp_path, keypair):
    _, _, key_path = keypair
    vault_path = tmp_path / "garbage.vault"
    vault_path.write_bytes(b"not a real vault")

    key = vb.load_site_key(key_path)
    result = vb.validate(vault_path, key)
    assert not result.valid
    assert "malformed" in result.reason.lower()
