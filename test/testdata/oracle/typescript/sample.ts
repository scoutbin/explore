import { readFileSync } from "node:fs";

export const DEFAULT_LIMIT = 50;

/** A named entity stored by the repository. */
export interface Entity {
  id: number;
  name: string;
}

export type Predicate<T> = (value: T) => boolean;

export enum Level {
  Low,
  High = 10,
}

export abstract class Repository<T extends Entity> {
  protected items = new Map<number, T>();

  constructor(private readonly label: string) {}

  abstract validate(item: T): boolean;

  add(item: T): void {
    if (!this.validate(item)) {
      throw new Error(`invalid ${this.label}: ${item.name}`);
    }
    this.items.set(item.id, item);
  }

  find(predicate: Predicate<T>): T | undefined {
    for (const item of this.items.values()) {
      if (predicate(item)) return item;
    }
    return undefined;
  }

  get size(): number {
    return this.items.size;
  }
}

export class UserRepository extends Repository<Entity> {
  validate(item: Entity): boolean {
    return item.name.length > 0; // names must not be empty
  }
}

export function loadUsers(path: string): Entity[] {
  const raw = readFileSync(path, "utf8");
  return JSON.parse(raw) as Entity[];
}

const double = (n: number): number => n * 2;

namespace Util {
  export function clamp(n: number, max = DEFAULT_LIMIT): number {
    return Math.min(double(n), max);
  }
}

export default Util;
