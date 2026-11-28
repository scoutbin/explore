package dev.example.store;

import java.util.HashMap;
import java.util.Map;

/** A named entity stored by the repository. */
public class Entity {
    private final int id;
    private final String name;

    public Entity(int id, String name) {
        this.id = id;
        this.name = name;
    }

    public String name() {
        return name.toUpperCase();
    }
}

interface Validator<T> {
    boolean validate(T item);

    default String label() {
        return "validator";
    }
}

class NonEmpty implements Validator<Entity> {
    @Override
    public boolean validate(Entity item) {
        return !item.name().isEmpty();
    }
}

enum Level {
    LOW,
    HIGH;

    int weight() {
        return ordinal() * 10;
    }
}

public abstract class Repository<T> extends Object implements Validator<T> {
    protected final Map<Integer, T> items = new HashMap<>();

    public void add(int id, T item) {
        if (!validate(item)) {
            throw new IllegalArgumentException("invalid item");
        }
        items.put(id, item);
    }

    public static Repository<Entity> users() {
        return new Repository<Entity>() {
            @Override
            public boolean validate(Entity item) {
                return new NonEmpty().validate(item);
            }
        };
    }
}
