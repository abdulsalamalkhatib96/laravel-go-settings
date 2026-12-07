package settings

import(
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

var validName=regexp.MustCompile("^[a-z][a-z0-9_]{0,63}$")
type field struct{ index int; name string; required, encrypted bool }
type Definition[T any] struct{
	group string
	fields []field
	defaults map[string]json.RawMessage
	validate func(T)error
	err error
}
func(d *Definition[T]) Group()string{return d.group}

// Define snapshots defaults immediately. Invalid definitions are rejected by Register.
func Define[T any](group string,defaults T)*Definition[T]{
	d:=&Definition[T]{group:group}
	t:=reflect.TypeOf((*T)(nil)).Elem()
	if t.Kind()!=reflect.Struct||!validName.MatchString(group){d.err=ErrInvalidType;return d}
	seen:=map[string]bool{}
	for i:=0;i<t.NumField();i++{
		f:=t.Field(i)
		if f.PkgPath!=""{continue}
		name,ok:=f.Tag.Lookup("settings")
		if name=="-"{continue}
		if !ok||!validName.MatchString(name)||seen[name]||f.Anonymous{d.err=fmt.Errorf("%w: invalid or duplicate field %s",ErrInvalidType,f.Name);return d}
		seen[name]=true
		d.fields=append(d.fields,field{i,name,f.Tag.Get("required")=="true",f.Tag.Get("encrypted")=="true"})
	}
	if len(d.fields)==0{d.err=ErrInvalidType;return d}
	d.defaults,d.err=d.encode(defaults)
	return d
}
// WithValidator returns a new definition; register the returned definition.
func(d *Definition[T]) WithValidator(fn func(T)error)*Definition[T]{copy:=*d;copy.validate=fn;return &copy}
func(d *Definition[T]) encode(value T)(map[string]json.RawMessage,error){
	out:=make(map[string]json.RawMessage,len(d.fields))
	r:=reflect.ValueOf(value)
	for _,f:=range d.fields{
		b,err:=json.Marshal(r.Field(f.index).Interface())
		if err!=nil{return nil,fmt.Errorf("%w: %s",ErrInvalidValue,f.name)}
		if f.required&&(string(b)=="null"||string(b)==`""`){return nil,fmt.Errorf("%w: %s",ErrMissingSetting,f.name)}
		out[f.name]=b
	}
	return out,nil
}
func(d *Definition[T]) decode(values map[string]json.RawMessage)(T,error){
	var out T
	r:=reflect.ValueOf(&out).Elem()
	for _,f:=range d.fields{
		b,ok:=values[f.name];if !ok{b,ok=d.defaults[f.name]}
		if !ok{return out,fmt.Errorf("%w: %s",ErrMissingSetting,f.name)}
		if f.required&&(string(b)=="null"||string(b)==`""`){return out,fmt.Errorf("%w: %s",ErrMissingSetting,f.name)}
		target:=r.Field(f.index)
		if strings.TrimSpace(string(b))=="null"{
			switch target.Kind(){case reflect.Pointer,reflect.Map,reflect.Slice,reflect.Interface:default:return out,fmt.Errorf("%w: %s",ErrInvalidType,f.name)}
		}
		if err:=json.Unmarshal(b,target.Addr().Interface());err!=nil{return out,fmt.Errorf("%w: %s",ErrInvalidType,f.name)}
	}
	return out,nil
}
func(d *Definition[T]) check(v T)error{
	if d.validate!=nil{
		// Do not expose arbitrary validator text, which may include secrets.
		if d.validate(v)!=nil{return ErrInvalidValue}
	}
	return nil
}
