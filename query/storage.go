package query

type DB interface {
	Get(key []byte) (value []byte, isFound bool, err error)
	Put(key, value []byte) error
	Delete(key []byte) (existed bool, err error)
}
