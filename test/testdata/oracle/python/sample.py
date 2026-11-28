"""Inventory helpers."""

import json
from dataclasses import dataclass

MAX_ITEMS = 100


def load(path):
    """Read an inventory file."""
    with open(path) as handle:
        return json.load(handle)


class Item:
    """A stock item."""

    def __init__(self, name, count=0):
        self.name = name
        self.count = count

    def restock(self, amount):
        """Add stock."""
        self.count += amount
        return self.count

    @property
    def empty(self):
        return self.count == 0

    @staticmethod
    def parse(text):
        name, _, count = text.partition(":")
        return Item(name, int(count))


class Warehouse(object):
    def __init__(self):
        self.items = {}

    def add(self, item):
        # keep the first item seen under a name
        self.items.setdefault(item.name, item)

    async def sync(self, client):
        data = await client.fetch(self.items)
        return data


def summarize(warehouse):
    names = [i.name for i in warehouse.items.values()]
    text = """
    names: {}
    """.format(", ".join(names))
    return text


def _private():
    return lambda x: x * 2
