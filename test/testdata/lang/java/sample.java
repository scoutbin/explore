package dev.scoutbin.sample;

import java.util.List;
import java.util.Map.Entry;
import static java.lang.Math.max;
import java.io.*;

/** Store keeps the sessions of a service. */
@Deprecated
public abstract class Store<T> extends Base implements Closeable {
    /** MAX caps the sessions. */
    public static final int MAX = 8;
    private final Map<String, T> cache = new HashMap<>();
    protected int hits, misses;
    String label;

    public Store() {
        super();
    }

    /** Gets a session. */
    @Override
    public T get(String key) {
        return cache.get(key);
    }

    private void touch(String key) {
        helper(key);
        util.run();
    }

    protected abstract void hook();

    static <U> List<U> listOf(U u) throws IOException {
        return List.of(u);
    }

    /** Inner is nested. */
    public static class Inner {
        int depth;
    }

    public interface Visitor {
        int LIMIT = 3;
        void visit(Store<?> store);
        default void done() {}
    }
}

public record Point(int x, int y) implements Shape {
    public Point {
        check(x);
    }

    double dist() {
        return Math.sqrt(x * x + y * y);
    }
}

/** Shape is anything with an area. */
interface Shape {
    double area();
}

@interface Marker {
    String value();
}

public enum Color implements Shape {
    RED(1),
    GREEN(2) {
        @Override
        public double area() {
            return 0;
        }
    };

    private final int code;

    Color(int code) {
        this.code = code;
    }

    public double area() {
        return code;
    }
}

abstract class Plain {
    void build() {
        new Store<String>();
        new Inner();
    }
}
