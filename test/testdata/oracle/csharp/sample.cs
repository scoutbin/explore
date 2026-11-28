using System;
using System.Collections.Generic;

namespace Example.Store
{
    /// <summary>A named entity stored by the repository.</summary>
    public class Entity
    {
        public int Id { get; }
        public string Name { get; }

        public Entity(int id, string name)
        {
            Id = id;
            Name = name;
        }

        public string Shout()
        {
            return Name.ToUpperInvariant();
        }
    }

    public interface IValidator<T>
    {
        bool Validate(T item);
    }

    public interface INamed : IValidator<Entity>
    {
        string Label();
    }

    public class NonEmpty : IValidator<Entity>
    {
        public bool Validate(Entity item)
        {
            return item.Name.Length > 0;
        }
    }

    public abstract class Repository<T> : IValidator<T>
        where T : class
    {
        protected readonly Dictionary<int, T> Items = new Dictionary<int, T>();

        public abstract bool Validate(T item);

        public void Add(int id, T item)
        {
            if (!Validate(item))
            {
                throw new ArgumentException("invalid item");
            }
            Items.Add(id, item);
        }

        public static Repository<Entity> Users()
        {
            List<string> names = new List<string>();
            Console.WriteLine(names.Count);
            return new UserRepository();
        }
    }

    public class UserRepository : Repository<Entity>
    {
        public override bool Validate(Entity item) => new NonEmpty().Validate(item);
    }
}
