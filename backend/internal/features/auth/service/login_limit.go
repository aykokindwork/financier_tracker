package service

import (
	"net/netip"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/ratelimit"
)

// attemptLimit считает неудачные входы и отдельно письма для сброса пароля.
type attemptLimit struct {
	byEmail *ratelimit.Limiter // одна почта с одного адреса. Только почту нельзя: чужой закрыл бы вход хозяину
	byIP    *ratelimit.Limiter // один адрес, любые почты. Больше, потому что за адресом бывает целый офис

	// Почту считаем со всех адресов вместе: иначе с разных адресов человека завалили бы письмами.
	// Хозяину это не мешает: ссылка приходит ему, кто бы её ни запросил.
	anyPlace bool
}

func newLoginLimit() attemptLimit {
	return attemptLimit{
		byEmail: ratelimit.New(5, 3*time.Minute),
		byIP:    ratelimit.New(30, time.Minute),
	}
}

// newResetLimit: три письма сразу, потом по одному в 20 минут.
func newResetLimit() attemptLimit {
	return attemptLimit{
		byEmail:  ratelimit.New(3, 20*time.Minute),
		byIP:     ratelimit.New(20, 3*time.Minute),
		anyPlace: true,
	}
}

// take вызывают до проверки пароля: bcrypt идёт 50 мс, и параллельные запросы проскочили бы мимо счётчика.
func (l attemptLimit) take(ip, email string) error {
	ip = network(ip)
	if wait, ok := l.byIP.Take(ip); !ok {
		return apperr.TooManyAttempts(wait)
	}

	if wait, ok := l.byEmail.Take(l.key(ip, email)); !ok {
		l.byIP.Return(ip)
		return apperr.TooManyAttempts(wait)
	}

	return nil
}

// success: ведро адреса целиком не наполняем, иначе перебор сбрасывали бы входом в свой аккаунт.
func (l attemptLimit) success(ip, email string) {
	ip = network(ip)
	l.byEmail.Reset(l.key(ip, email))
	l.byIP.Return(ip)
}

// giveBack: пароль не проверили из-за нашей ошибки, попытка не считается.
func (l attemptLimit) giveBack(ip, email string) {
	ip = network(ip)
	l.byEmail.Return(l.key(ip, email))
	l.byIP.Return(ip)
}

// forgive забывает ошибки с этой почтой, не трогая счётчик адреса.
func (l attemptLimit) forgive(ip, email string) {
	l.byEmail.Reset(l.key(network(ip), email))
}

func (l attemptLimit) key(ip, email string) string {
	if l.anyPlace {
		return email
	}

	return ip + " " + email
}

// network: в IPv6 одному человеку выдают сразу целую сеть /64, поэтому считаем её одним адресом.
func network(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Unmap().Is4() {
		return ip
	}

	return netip.PrefixFrom(addr.WithZone(""), 64).Masked().String()
}
