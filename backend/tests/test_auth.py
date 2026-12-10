"""JWT verification: tokens are minted by the Go gateway (HS256, shared
JWT_SECRET, claims ``user_id`` + ``role``); this service only verifies them."""
import base64
import time

import jwt
import pytest
from fastapi import Depends, FastAPI, HTTPException
from fastapi.security import HTTPAuthorizationCredentials
from fastapi.testclient import TestClient

from app.auth import TokenUser, decode_token, require_auth, require_manager
from tests.fakes import GO_DEV_SECRET, bearer, make_token


def _status(exc_info):
    return exc_info.value.status_code, exc_info.value.detail


# The HS256 example token from jwt.io, signed with "your-256-bit-secret" by an
# implementation other than the one under test. Pins real HMAC-SHA256 interop
# (what lets a Go-minted token verify here), whichever `jwt` module is loaded.
JWT_IO_TOKEN = (
    "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9."
    "eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyfQ."
    "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
)


def test_token_signed_elsewhere_with_the_shared_secret_verifies(monkeypatch):
    monkeypatch.setenv("JWT_SECRET", "your-256-bit-secret")
    # No user_id/role claims in that token: defaults, not an error.
    assert decode_token(JWT_IO_TOKEN) == TokenUser(userId=0, role="")
    # Same signature over forged claims (user_id 1, role manager) must not verify.
    header, _payload, signature = JWT_IO_TOKEN.split(".")
    forged = base64.urlsafe_b64encode(b'{"user_id":1,"role":"manager"}').rstrip(b"=").decode()
    with pytest.raises(HTTPException) as exc:
        decode_token(f"{header}.{forged}.{signature}")
    assert _status(exc) == (401, "Waktu masuk Anda sudah habis. Silakan masuk lagi.")


def test_decode_token_without_a_configured_secret_fails_closed(monkeypatch):
    # No compiled-in fallback: a token signed with the old public default must
    # not verify just because the deployment forgot JWT_SECRET.
    monkeypatch.delenv("JWT_SECRET", raising=False)
    with pytest.raises(HTTPException) as exc:
        decode_token(make_token(secret=GO_DEV_SECRET))
    assert _status(exc) == (503, "Layanan AI belum siap karena pengaturan servernya belum lengkap. Hubungi pengelola teknis.")


def test_decode_token_with_go_dev_fallback_secret():
    assert decode_token(make_token(role="instructor", user_id=42)) == TokenUser(userId=42, role="instructor")


def test_decode_token_uses_shared_jwt_secret_from_env(monkeypatch):
    monkeypatch.setenv("JWT_SECRET", "prod-shared-secret")
    token = make_token(role="manager", user_id=7, secret="prod-shared-secret")
    assert decode_token(token) == TokenUser(userId=7, role="manager")
    # Once a real secret is configured, the dev fallback no longer verifies.
    with pytest.raises(HTTPException) as exc:
        decode_token(make_token(secret=GO_DEV_SECRET))
    assert _status(exc) == (401, "Waktu masuk Anda sudah habis. Silakan masuk lagi.")


def test_decode_token_numeric_string_user_id_is_coerced():
    assert decode_token(make_token(user_id="15")).userId == 15


def test_decode_token_missing_claims_default():
    token = jwt.encode({"exp": int(time.time()) + 60}, GO_DEV_SECRET, algorithm="HS256")
    assert decode_token(token) == TokenUser(userId=0, role="")


@pytest.mark.parametrize(
    "token",
    [
        pytest.param(make_token(exp_in=-10), id="expired"),
        pytest.param(make_token(secret="some-other-secret"), id="wrong-secret"),
        pytest.param("not.a.jwt", id="garbage"),
        pytest.param(
            jwt.encode({"user_id": 1, "role": "manager"}, GO_DEV_SECRET, algorithm="HS512"),
            id="wrong-algorithm",
        ),
        # Validly signed but a non-numeric user_id must fail closed (401, not 500).
        pytest.param(make_token(user_id="abc"), id="non-numeric-user-id"),
        pytest.param(make_token(user_id=[1]), id="list-user-id"),
    ],
)
def test_decode_token_rejects_with_401(token):
    with pytest.raises(HTTPException) as exc:
        decode_token(token)
    assert _status(exc) == (401, "Waktu masuk Anda sudah habis. Silakan masuk lagi.")


def test_require_auth_without_credentials_is_401():
    with pytest.raises(HTTPException) as exc:
        require_auth(None)
    assert _status(exc) == (401, "Silakan masuk dulu untuk membuka fitur ini.")


def test_require_auth_decodes_bearer_credentials():
    creds = HTTPAuthorizationCredentials(scheme="Bearer", credentials=make_token(role="employee", user_id=3))
    assert require_auth(creds) == TokenUser(userId=3, role="employee")


@pytest.mark.parametrize("role", ["employee", "instructor", ""])
def test_require_manager_rejects_other_roles_with_403(role):
    with pytest.raises(HTTPException) as exc:
        require_manager(TokenUser(userId=1, role=role))
    assert _status(exc) == (403, "Fitur ini hanya untuk manajer.")


def test_require_manager_passes_manager_through():
    user = TokenUser(userId=9, role="manager")
    assert require_manager(user) is user


def test_dependencies_over_http():
    # No route in the service uses require_manager yet, so mount a probe app to
    # check the dependency chain (bearer -> require_auth -> require_manager).
    probe = FastAPI()

    @probe.get("/any")
    def any_user(user: TokenUser = Depends(require_auth)):
        return user.model_dump()

    @probe.get("/manager")
    def manager_only(user: TokenUser = Depends(require_manager)):
        return user.model_dump()

    client = TestClient(probe)
    assert client.get("/any").status_code == 401
    assert client.get("/any", headers={"Authorization": "Basic abc"}).status_code == 401
    assert client.get("/any", headers=bearer(make_token(role="employee", user_id=5))).json() == {
        "userId": 5,
        "role": "employee",
    }
    r = client.get("/manager", headers=bearer(make_token(role="instructor")))
    assert (r.status_code, r.json()) == (403, {"detail": "Fitur ini hanya untuk manajer."})
    assert client.get("/manager", headers=bearer(make_token(role="manager", user_id=2))).json() == {
        "userId": 2,
        "role": "manager",
    }
