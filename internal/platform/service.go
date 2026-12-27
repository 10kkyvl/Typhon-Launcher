package platform

import "reflect"

// OptionalService keeps a nil service pointer absent when a constructor
// accepts it through an interface. A non-nil interface holding a nil
// pointer would pass the availability check and panic on first use.
func OptionalService[T any](service T) T {
	if v := reflect.ValueOf(service); v.Kind() == reflect.Pointer && v.IsNil() {
		var absent T
		return absent
	}
	return service
}
