"""Minimal stand-in for PyJWT (HMAC algorithms only), for broken environments.

app/auth.py needs PyJWT (``jwt.decode``, ``jwt.PyJWTError``). Some machines
also have the unrelated ``jwt`` distribution installed, which writes into the
same ``jwt/`` package directory and replaces PyJWT's ``__init__``; ``import jwt``
then has no ``decode``. conftest swaps this module in as ``jwt`` ONLY in that
case, so the auth tests can run without reinstalling anything. With a working
PyJWT (Docker, or ``pip install -r requirements.txt`` into a clean venv) the real
library is used and this file is ignored.

It implements the subset the service relies on, with PyJWT's semantics:
HS256/384/512 encode, ``decode`` with a required ``algorithms`` allow-list,
signature check, and ``exp`` expiry; errors are PyJWTError subclasses.
test_auth.py checks it against an HS256 vector produced independently.
"""
import base64
import hashlib
import hmac
import json
import time

__fallback__ = True

_HASHES = {"HS256": hashlib.sha256, "HS384": hashlib.sha384, "HS512": hashlib.sha512}


class PyJWTError(Exception):
    pass


class InvalidTokenError(PyJWTError):
    pass


class DecodeError(InvalidTokenError):
    pass


class InvalidSignatureError(DecodeError):
    pass


class ExpiredSignatureError(InvalidTokenError):
    pass


class InvalidAlgorithmError(InvalidTokenError):
    pass


def _b64encode(data: bytes) -> str:
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode("ascii")


def _b64decode(text: str) -> bytes:
    return base64.urlsafe_b64decode(text + "=" * (-len(text) % 4))


def _json(obj) -> bytes:
    return json.dumps(obj, separators=(",", ":")).encode("utf-8")


def _sign(alg: str, key: str, signing_input: bytes) -> bytes:
    return hmac.new(key.encode("utf-8"), signing_input, _HASHES[alg]).digest()


def encode(payload: dict, key: str, algorithm: str = "HS256") -> str:
    if algorithm not in _HASHES:
        raise NotImplementedError(f"fallback supports {sorted(_HASHES)} only")
    signing_input = f"{_b64encode(_json({'alg': algorithm, 'typ': 'JWT'}))}.{_b64encode(_json(payload))}"
    return f"{signing_input}.{_b64encode(_sign(algorithm, key, signing_input.encode('ascii')))}"


def decode(jwt: str, key: str, algorithms=None) -> dict:
    if not algorithms:
        raise DecodeError('It is required that you pass in a value for the "algorithms" argument')
    try:
        header_b64, payload_b64, sig_b64 = jwt.split(".")
        header = json.loads(_b64decode(header_b64))
        payload = json.loads(_b64decode(payload_b64))
        signature = _b64decode(sig_b64)
    except (ValueError, TypeError, AttributeError) as exc:
        raise DecodeError(f"Invalid token: {exc}") from exc
    alg = header.get("alg") if isinstance(header, dict) else None
    if alg not in algorithms or alg not in _HASHES:
        raise InvalidAlgorithmError("The specified alg value is not allowed")
    expected = _sign(alg, key, f"{header_b64}.{payload_b64}".encode("ascii"))
    if not hmac.compare_digest(signature, expected):
        raise InvalidSignatureError("Signature verification failed")
    if not isinstance(payload, dict):
        raise DecodeError("Invalid payload string: must be a json object")
    if "exp" in payload:
        if not isinstance(payload["exp"], (int, float)):
            raise DecodeError("Expiration Time claim (exp) must be an integer.")
        if payload["exp"] <= time.time():
            raise ExpiredSignatureError("Signature has expired")
    return payload
