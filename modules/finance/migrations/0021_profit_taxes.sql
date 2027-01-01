-- The taxes on the profit are a part of their own, after the operating result. An agency that pays none has no category in it.
ALTER TABLE categories DROP CONSTRAINT categories_part_check;
ALTER TABLE categories ADD CONSTRAINT categories_part_check CHECK (part IN ('revenue', 'tax', 'job', 'team', 'fixed', 'bank', 'gain', 'outside'));
