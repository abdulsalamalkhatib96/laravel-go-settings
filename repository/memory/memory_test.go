package memory_test
import(
 "testing"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/repository"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/repository/contracttest"
 "github.com/abdulsalamalkhatib96/laravel-go-settings/repository/memory"
)
func TestContract(t *testing.T){contracttest.Run(t,func(t *testing.T)repository.Repository{return memory.New()})}
