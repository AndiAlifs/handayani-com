"""Validates the JWT issued by the NYAMPE Go service.

FastAPI does NOT mint tokens or store users — the Go gateway owns
authentication. This module only *verifies* the
incoming Bearer token: HS256, signed with the shared JWT_SECRET. The Go token
carries `user_id` and `role` claims (roles: employee | manager | instructor).
`manager` is the elevated/admin-equivalent role.
"""
import os

import jwt
from fastapi import Depends, HTTPException, status
from fastapi.security import HTTPAuthorizationCredentials, HTTPBearer
from pydantic import BaseModel

_ALGORITHM = "HS256"
_bearer = HTTPBearer(auto_error=False)


class TokenUser(BaseModel):
    userId: int
    role: str


def _secret() -> str:
    # No fallback key. The Go gateway refuses to start without JWT_SECRET; a
    # compiled-in default here would be public knowledge, so anyone able to
    # reach this service could mint a manager token for it. Fail closed.
    secret = os.getenv("JWT_SECRET", "")
    if not secret:
        raise HTTPException(
            status_code=status.HTTP_503_SERVICE_UNAVAILABLE,
            detail="Layanan AI belum siap karena pengaturan servernya belum lengkap. Hubungi pengelola teknis.",
        )
    return secret


def decode_token(token: str) -> "TokenUser":
    try:
        payload = jwt.decode(token, _secret(), algorithms=[_ALGORITHM])
        # Parse the claim inside the guard: a validly-signed token with a
        # non-numeric user_id must fail closed as 401, not bubble up as a 500.
        user_id = int(payload.get("user_id", 0))
    except (jwt.PyJWTError, ValueError, TypeError):
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED, detail="Waktu masuk Anda sudah habis. Silakan masuk lagi."
        )
    return TokenUser(userId=user_id, role=payload.get("role", ""))


def require_auth(creds: HTTPAuthorizationCredentials = Depends(_bearer)) -> "TokenUser":
    """Any authenticated NYAMPE user."""
    if creds is None:
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED, detail="Silakan masuk dulu untuk membuka fitur ini."
        )
    return decode_token(creds.credentials)


def require_manager(user: "TokenUser" = Depends(require_auth)) -> "TokenUser":
    """Manager-only endpoints (the admin-equivalent role)."""
    if user.role != "manager":
        raise HTTPException(
            status_code=status.HTTP_403_FORBIDDEN, detail="Fitur ini hanya untuk manajer."
        )
    return user


def require_roles(*roles: str):
    """Any of the given roles, for endpoints two audiences share."""

    def dependency(user: "TokenUser" = Depends(require_auth)) -> "TokenUser":
        if user.role not in roles:
            raise HTTPException(
                status_code=status.HTTP_403_FORBIDDEN, detail="Akun Anda tidak punya akses ke fitur ini."
            )
        return user

    return dependency
