"""Sessions for a service."""

import os
import os.path as osp, sys
from collections import OrderedDict
from .store import Store as S
from .. import util
from __future__ import annotations

MAX_SESSIONS = 8
default_ttl: int = 24 * 60
_registry = {}
a, b = 1, 2

type Handle = int


def helper(x, y=2):
    """Add y to x.

    Used by tests only.
    """
    return x + y


async def fetch(url: str) -> bytes:
    return await get(url)


def one_liner(): return 1


def _private():
    def nested(n):
        return n

    return nested(1)


@decorator
@other(arg=1)
def decorated(a, b) -> int:
    '''Decorated docstring.'''
    return a


class Base(object):
    pass


class Store(Base, metaclass=Meta):
    """A store of sessions.

    It holds them in memory.
    """

    LIMIT = 10
    name: str = "store"
    count = 0

    def __init__(self, db):
        self.db = db
        helper(1)

    def create(self, user) -> "Session":
        return self.db.insert(user)

    @property
    def size(self):
        """Number of sessions."""
        return len(self.db)

    @staticmethod
    @cache
    def build():
        pass

    class Inner:
        def run(self): ...

    async def close(self):
        await self.db.close()


@dataclass
class Point:
    x: int
    y: int = 0


if os.name == "nt":
    def platform():
        return "nt"

# A comment above is not a docstring.
def no_doc():
    # A comment before the docstring does not stop it from being one.
    """The docstring."""
    pass


def commented(x):
    # a comment first
    return x


def after_statement():
    x = 1
    """A string after a statement is not a docstring."""
    return x


print(Store(1).create("u"))
