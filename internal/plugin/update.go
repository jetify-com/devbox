package plugin

import "errors"

func Update() error {
	return errors.Join(githubCache.Clear(), gitCache.Clear())
}
