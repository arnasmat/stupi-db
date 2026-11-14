package query

type Storage interface {
	Get(key string) (value string, isFound bool, err error)
	Put(key, value string) error
	Delete(key string) (existed bool, err error)
}
