using System;
using System.Collections.Generic;
using static System.Math;
using Json = System.Text.Json;
global using System.IO;

namespace Dev.Scoutbin.Sample
{
    /// <summary>Store keeps the sessions of a service.</summary>
    [Serializable]
    public class Store<T> : Base, IDisposable
    {
        /// <summary>The cap on sessions.</summary>
        public const int Max = 8;
        private readonly Dictionary<string, T> cache = new();
        protected int hits, misses;
        internal static string Label;
        public event Action Changed;

        public Store()
        {
            Reset();
        }

        /// <summary>Gets a session.</summary>
        [Obsolete]
        public T Get(string key) => cache[key];

        public string Name { get; set; }

        protected virtual int Size => cache.Count;

        private void Reset()
        {
            helper.Run();
            int Local() => 1;
            var d = new Dictionary<string, int>();
            var s = new Store<int>();
        }

        public void Dispose() { }

        public class Inner
        {
            int depth;
        }
    }

    public record Point(int X, int Y);

    public record Person
    {
        public string First { get; init; }
    }

    public readonly struct Pair
    {
        public int A, B;
    }

    /// <summary>Shape is anything with an area.</summary>
    public interface IShape
    {
        double Area();
        string Label { get; }
    }

    public enum Color
    {
        Red,
        Green = 2,
    }

    public delegate void Handler(int code);

    internal class Plain { }
}

namespace Dev.Scoutbin.Other;

class Scoped { }
