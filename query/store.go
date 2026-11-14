package query

type Store interface {
	Get(key string) (value string, found bool, err error)
	Put(key, value string) error
	Delete(key string) (existed bool, err error)
}
